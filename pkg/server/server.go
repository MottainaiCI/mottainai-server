/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package server manages the lifecycle of the Mottainai HTTP server:
// setup of the services, registration of the API versions, start of
// the background jobs, listening (HTTP or HTTPS) and the graceful
// shutdown on SIGTERM/SIGINT.
package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	apiv1 "github.com/MottainaiCI/mottainai-server/pkg/api/v1"
	forgehooks "github.com/MottainaiCI/mottainai-server/pkg/api/v1/forgehooks"
	auth "github.com/MottainaiCI/mottainai-server/pkg/auth"
	instances "github.com/MottainaiCI/mottainai-server/pkg/instances"
	mottainai "github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	runner "github.com/MottainaiCI/mottainai-server/pkg/runner"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	logrus "github.com/sirupsen/logrus"
)

// Mode defines which services are exposed by the server.
type Mode int

const (
	// ModeAPI exposes the API, the files, the branding images and,
	// when web.embed_webhookserver is enabled, the forge webhooks
	// (daemon command).
	ModeAPI Mode = iota
	// ModeWebHook exposes only the forge webhooks.
	ModeWebHook
)

func (m Mode) String() string {
	switch m {
	case ModeWebHook:
		return "webhook"
	}
	return "api"
}

// ShutdownTimeout is the max time to wait the end of the requests in
// progress on shutdown.
const ShutdownTimeout = 30 * time.Second

// Server is the Mottainai HTTP server.
type Server struct {
	Config *setting.Config
	Mode   Mode

	Core    *mottainai.Mottainai
	Handler *api.Handler
	// Registration of the instance in the history of the server
	// instances (nil if the registration failed).
	Instance *instances.Registry
	// Services exposed by the server (set by Setup).
	Services []string

	httpServer *http.Server
}

// New creates the server. The services are created by Setup.
func New(config *setting.Config, mode Mode) *Server {
	return &Server{Config: config, Mode: mode}
}

func (s *Server) log() *logrus.Entry {
	return s.Core.Logger.WithFields(logrus.Fields{
		"component": "server",
		"mode":      s.Mode.String(),
	})
}

// Setup creates the services and registers the routes.
func (s *Server) Setup() error {
	s.Core = mottainai.Classic(s.Config)

	providers, err := auth.NewRegistryFromConfig(s.Config, s.Core.DB)
	if err != nil {
		return fmt.Errorf("authentication providers: %w", err)
	}
	s.Handler = api.NewHandler(s.Core, providers)

	s.Services = nil
	switch s.Mode {
	case ModeWebHook:
		if err := forgehooks.InitWebHooks(s.Handler); err != nil {
			return err
		}
		s.Services = append(s.Services, instances.ServiceWebHook)
		return nil
	case ModeAPI:
		// The branding images of the dashboard are part of the API.
		apiv1.InitBranding(s.Handler)
		if s.Config.GetWeb().EmbedWebHookServer {
			if err := forgehooks.InitWebHooks(s.Handler); err != nil {
				return err
			}
			s.Services = append(s.Services, instances.ServiceWebHook)
		}
	}

	if err := apiv1.InitApiV1(s.Handler); err != nil {
		return fmt.Errorf("API v1: %w", err)
	}
	apiv1.InitFiles(s.Handler)
	s.Services = append([]string{instances.ServiceAPI, instances.ServiceFiles}, s.Services...)
	return nil
}

// SetupAdminUser creates the superadmin (bootstrap).
func (s *Server) SetupAdminUser() error {
	return s.Core.SetupAdminUser()
}

// Start starts the background jobs and the HTTP listener. It returns
// immediately: the errors of the listener are sent to the channel.
func (s *Server) Start() <-chan error {
	errs := make(chan error, 1)

	s.registerInstance()

	if s.Mode == ModeWebHook {
		s.Core.Runner.Start()
	} else {
		s.Core.StartBackground()
	}

	general := s.Config.GetGeneral()
	s.httpServer = &http.Server{
		Addr:              s.Core.ListenAddr(),
		Handler:           s.Core,
		ReadHeaderTimeout: 30 * time.Second,
	}

	s.log().WithField("url", s.Core.URL()).Info("Server listening")

	go func() {
		var err error
		if general.TLSCert != "" && general.TLSKey != "" {
			err = s.httpServer.ListenAndServeTLS(general.TLSCert, general.TLSKey)
		} else {
			err = s.httpServer.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
		close(errs)
	}()

	return errs
}

// Shutdown stops the listener waiting the requests in progress and
// then the background jobs.
func (s *Server) Shutdown(ctx context.Context) error {
	var err error
	if s.httpServer != nil {
		err = s.httpServer.Shutdown(ctx)
	}
	s.Core.StopBackground()
	if s.Instance != nil {
		if serr := s.Instance.Stop(); serr != nil {
			s.log().WithField("error", serr.Error()).Warn("Failed to mark the instance stopped")
		}
	}
	return err
}

// registerInstance stores the instance in the history of the server
// instances and registers the job that updates its last_seen. A failure
// doesn't block the server.
func (s *Server) registerInstance() {
	web := s.Config.GetWeb()
	opts := instances.RegisterOptions{Services: s.Services, URL: s.Core.URL(), Listen: s.Core.ListenAddr()}
	id, created, err := web.ResolveInstanceID()
	if err != nil {
		// The server starts anyway with an id valid only for this run.
		s.log().WithFields(logrus.Fields{
			"id_file": web.GetInstanceIDFile(),
			"error":   err.Error(),
		}).Warn("Instance id file not usable: the instance id changes at every start")
	} else {
		opts.ID, opts.IDFile = id, web.GetInstanceIDFile()
	}

	reg, conflict, err := instances.Register(s.Core.DB.Driver, s.Config, opts)
	if err != nil {
		s.log().WithField("error", err.Error()).Warn("Failed to register the server instance")
		return
	}
	s.Instance = reg
	if conflict != nil {
		s.log().WithFields(logrus.Fields{
			"instance": reg.ID(),
			"host":     conflict.Hostname,
			"pid":      conflict.PID,
			"id_file":  opts.IDFile,
		}).Warn("The instance id is alive on another node: the id file is shared or copied, " +
			"remove it to generate a new id")
	}
	s.log().WithFields(logrus.Fields{
		"instance": reg.ID(),
		"id_file":  opts.IDFile,
		"new_id":   created,
	}).Info("Server instance registered")
	// The backends must be the same on all the instances (a namespace
	// stores only the name of its backend).
	if diff, err := reg.CheckStorage(); err != nil {
		s.log().WithField("error", err.Error()).Warn("Failed to compare the storage with the other instances")
	} else {
		for _, d := range diff {
			s.log().WithField("component", "storage").Warn("Storage different from another instance: " + d)
		}
	}

	_, err = s.Core.Runner.AddJob("server_instance_heartbeat",
		time.Now().Add(instances.HeartbeatInterval), instances.HeartbeatInterval, true,
		func(ctx context.Context, j *runner.Job) {
			if err := reg.Heartbeat(); err != nil {
				s.log().WithField("error", err.Error()).Warn("Failed to update the server instance")
			}
		})
	if err != nil {
		s.log().WithField("error", err.Error()).Warn("Failed to setup the server instance heartbeat")
	}
}

// Cleanup releases the resources of the server.
func (s *Server) Cleanup() {
	if s.Core != nil && s.Core.DB != nil {
		if c, ok := s.Core.DB.Driver.(interface{ Close() error }); ok {
			c.Close()
		}
	}
}

// Run starts the server and waits a termination signal (SIGTERM or
// SIGINT) or an error of the listener; then it executes the graceful
// shutdown.
func (s *Server) Run() error {
	errs := s.Start()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)

	var runErr error
	select {
	case sig := <-signals:
		s.log().WithField("signal", sig.String()).Info(
			fmt.Sprintf("Graceful shutdown (timeout %s)", ShutdownTimeout))
	case err, ok := <-errs:
		if ok && err != nil {
			runErr = err
			s.log().WithField("error", err.Error()).Error("HTTP listener stopped")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), ShutdownTimeout)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil && runErr == nil {
		runErr = err
	}
	s.log().Info("Server stopped")
	return runErr
}

// StartServer creates, setups and runs the server until a termination
// signal.
func StartServer(config *setting.Config, mode Mode, setupAdmin bool) error {
	s := New(config, mode)
	defer s.Cleanup()

	if err := s.Setup(); err != nil {
		return err
	}
	if setupAdmin {
		if err := s.SetupAdminUser(); err != nil {
			return fmt.Errorf("setup admin user: %w", err)
		}
	}
	return s.Run()
}

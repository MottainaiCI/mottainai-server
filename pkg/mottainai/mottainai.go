/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	stdcontext "context"
	"errors"
	"fmt"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	providers "github.com/MottainaiCI/mottainai-server/pkg/integration/providers"
	"net/http"
	"os"
	"sync"
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	context "github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	layout "github.com/MottainaiCI/mottainai-server/pkg/layout"
	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	quota "github.com/MottainaiCI/mottainai-server/pkg/quota"
	runner "github.com/MottainaiCI/mottainai-server/pkg/runner"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	stats "github.com/MottainaiCI/mottainai-server/pkg/stats"
	agenttask "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	taskmanager "github.com/MottainaiCI/mottainai-server/pkg/tasks/manager"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"
	logrus "github.com/sirupsen/logrus"

	"github.com/gofrs/uuid"
	echo "github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	cron "github.com/robfig/cron"
)

// Mottainai is the HTTP server (echo) with the services of the server.
type Mottainai struct {
	Echo *echo.Echo
	// App is the group of the routes under web.application_subpath.
	App *echo.Group

	Config      *setting.Config
	Logger      *logging.Logger
	DB          *database.Database
	Backend     blobstore.Backend
	Services    *context.Services
	TaskHandler *taskmanager.TaskHandler
	// Registry of the git forges used by the webhooks.
	Forges *forge.Registry
	// Collector of the daily task statistics.
	Stats *stats.Collector
	// Quotas of organizations and namespaces (nil when disabled).
	Quotas *quota.Manager

	Mutex sync.Mutex
	// Runner of the background jobs of the server (healthcheck,
	// webhook watcher, etc.)
	Runner *runner.Runner

	cronMutex sync.Mutex
	cron      *cron.Cron
}

// Cron returns the scheduler of the plans.
func (m *Mottainai) Cron() *cron.Cron {
	m.cronMutex.Lock()
	defer m.cronMutex.Unlock()
	return m.cron
}

// Classic creates the core of the server with the configuration:
// logger, database, storage backend, sessions and the HTTP router with
// the common middlewares. The HTTP lifecycle (listen, signals, graceful
// shutdown) is managed by pkg/server.
func Classic(config *setting.Config) *Mottainai {
	logger := logging.New()
	logger.SetupWithConfig(true, config)
	logger.WithFields(logrus.Fields{
		"component": "core",
	}).Info("Starting")

	database.NewDatabase(config)
	if err := orgmanager.NewManager(database.DBInstance.Driver).EnsureCollections(); err != nil {
		logger.WithFields(logrus.Fields{
			"component": "core",
			"error":     err.Error(),
		}).Fatal("Error on setup the collections")
	}
	if err := audit.EnsureCollection(database.DBInstance.Driver); err != nil {
		logger.WithFields(logrus.Fields{
			"component": "core",
			"error":     err.Error(),
		}).Fatal("Error on setup the collection of the audit trail")
	}
	if err := providers.NewRegistry(database.DBInstance.Driver, config).EnsureCollections(); err != nil {
		logger.WithFields(logrus.Fields{
			"component": "core",
			"error":     err.Error(),
		}).Fatal("Error on setup the collections of the integrations")
	}

	store, err := blobstore.Setup(config)
	// Backend of the namespaces (storage.namespace_backends).
	blobstore.SetRouteLookup(orgmanager.NewManager(database.DBInstance.Driver).NamespaceRouteByPath)
	if err != nil {
		logger.WithFields(logrus.Fields{
			"component": "core",
			"error":     err.Error(),
		}).Fatal("Error on setup storage backend")
	}
	logger.WithFields(logrus.Fields{
		"component": "core",
		"backend":   store.Type(),
	}).Info("Storage backend")

	// Quotas of organizations and namespaces.
	quotas, err := quota.NewManager(config.GetStorage(), database.DBInstance.Driver, store)
	if err != nil {
		logger.WithFields(logrus.Fields{
			"component": "core",
			"error":     err.Error(),
		}).Fatal("Error on setup the quotas")
	}
	if quotas != nil {
		store = quota.WrapBackend(store, quotas)
		blobstore.SetDefault(store)
		logger.WithFields(logrus.Fields{
			"component": "core",
			"provider":  quotas.Provider.Name(),
		}).Info("Quotas enabled")
	}

	sessions, err := context.NewSessionStore(config.GetWeb())
	if err != nil {
		logger.WithFields(logrus.Fields{
			"component": "core",
			"error":     err.Error(),
		}).Fatal("Error on setup sessions")
	}
	if sessions.Generated {
		logger.WithFields(logrus.Fields{
			"component": "core",
		}).Warn("web.session_key not configured: generated a random session key " +
			"(the sessions are lost on restart and aren't shared between instances)")
	}

	services := &context.Services{
		Config:   config,
		DB:       database.DBInstance,
		Logger:   logger,
		Backend:  store,
		Sessions: sessions,
	}

	// The GET routes answer also to HEAD (like macaron).
	e := echo.NewWithConfig(echo.Config{
		Router: echo.NewRouter(echo.RouterConfig{AutoHandleHEAD: true}),
	})
	e.HTTPErrorHandler = context.ErrorHandler(services)
	e.Use(logging.EchoLogger(logger))
	e.Use(middleware.Recover())
	// CORS for the dashboards on other origins (before the
	// authentication: the preflight requests are anonymous).
	cors, err := context.CORS(config.GetWeb())
	if err != nil {
		logger.WithFields(logrus.Fields{
			"component": "core",
			"error":     err.Error(),
		}).Fatal("Invalid CORS configuration")
	}
	if cors != nil {
		e.Use(cors)
	}
	e.Use(context.Contexter(services))
	// Audit trail of the operations of the users.
	e.Use(context.Auditer(services))

	m := &Mottainai{
		Echo:        e,
		App:         e.Group(config.GetWeb().GroupAppPath()),
		Config:      config,
		Logger:      logger,
		DB:          database.DBInstance,
		Backend:     store,
		Services:    services,
		TaskHandler: taskmanager.DefaultTaskHandler(config),
		Quotas:      quotas,
		Runner:      runner.NewRunner("server"),
		cron:        cron.New(),
	}
	m.Stats = stats.NewCollector(config, logger, m.DB.Driver)

	// Honoring first Posix TMPDIR and if
	// TMPDIR is not set I use web.upload_tmpdir
	// to prevent large files to be stored in ram instead of disk
	if os.Getenv("TMPDIR") == "" {
		os.Setenv("TMPDIR", config.GetWeb().UploadTmpDir)
	}

	if config.GetWeb().EmbedWebHookServer {
		SetupWebHook(m)
	}

	return m
}

// ServeHTTP implements http.Handler.
func (m *Mottainai) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.Echo.ServeHTTP(w, r)
}

// ListenAddr returns the address of the HTTP server.
func (m *Mottainai) ListenAddr() string {
	return fmt.Sprintf("%s:%s", m.Config.GetWeb().HTTPAddr, m.Config.GetWeb().HTTPPort)
}

// URL returns the URL where the HTTP server listens.
func (m *Mottainai) URL() string {
	return fmt.Sprintf("%s://%s", m.Config.GetWeb().Protocol, m.ListenAddr())
}

// Manager returns the manager of organizations, projects and of their
// resources.
func (m *Mottainai) Manager() *orgmanager.Manager {
	return orgmanager.NewManager(m.DB.Driver)
}

// StartBackground starts the background jobs of the server: the
// scheduler of the plans, the healthcheck of tasks and nodes and the
// collector of the statistics.
func (m *Mottainai) StartBackground() {
	config := m.Config
	l := m.Logger

	l.WithFields(logrus.Fields{
		"component": "core",
		"engine":    config.GetDatabase().DBEngine,
	}).Info("Database Configuration")

	m.Cron().Start()
	m.LoadPlans()

	if err := m.HealthCheckRun(config.GetWeb().HealthCheckInterval); err != nil {
		l.WithFields(logrus.Fields{
			"component": "core",
			"error":     err.Error(),
		}).Error("Failed to setup healthcheck")
	}
	if config.GetStats().Enable {
		if err := m.Stats.Register(m.Runner); err != nil {
			l.WithFields(logrus.Fields{
				"component": "core",
				"error":     err.Error(),
			}).Error("Failed to setup daily task stats job")
		}
	}

	if a := config.GetAudit(); a.RetentionEnable && a.RetentionDays > 0 {
		days := a.RetentionDays
		if err := m.registerAuditCleanup(days); err != nil {
			l.WithFields(logrus.Fields{
				"component": "core",
				"error":     err.Error(),
			}).Error("Failed to setup the cleanup of the audit trail")
		}
	}

	m.Runner.Start()
}

// registerAuditCleanup registers the job that removes the audit events
// older than days (audit.retention_days). Only the instances with
// audit.retention_enable run it.
func (m *Mottainai) registerAuditCleanup(days int) error {
	interval, err := m.Config.GetAudit().GetCleanupInterval()
	if err != nil {
		return err
	}
	_, err = m.Runner.Every("audit-cleanup", interval, func(ctx stdcontext.Context, job *runner.Job) {
		n, err := audit.Cleanup(m.DB.Driver, days, time.Now())
		fields := logrus.Fields{"component": "audit", "retention_days": days, "removed": n}
		if err != nil {
			m.Logger.WithFields(fields).Error("Error on cleanup of the audit trail: " + err.Error())
			return
		}
		if n > 0 {
			m.Logger.WithFields(fields).Info("Audit events removed")
		}
	})
	return err
}

// StopBackground stops the background jobs.
func (m *Mottainai) StopBackground() {
	m.Runner.Stop()
	m.Cron().Stop()
}

// Shutdown stops the background jobs (used by the tests).
func (m *Mottainai) Shutdown(ctx stdcontext.Context) error {
	m.StopBackground()
	return nil
}

func (m *Mottainai) ProcessPipeline(docID string) (bool, error) {
	result := true
	var rerr error
	func() {
		d, config := m.DB, m.Config
		pip, err := d.Driver.GetPipeline(config, docID)
		if err != nil {
			rerr = err
			result = false
			return
		}

		errOnSend := false
		if pip.IsDag() {
			// DAG: the roots are sent now, the scheduler sends the
			// other tasks when their dependencies end with success.
			roots, err := pip.DagRoots()
			if err != nil {
				rerr = err
				result = false
				return
			}
			for _, t := range roots {
				if _, err := m.SendTask(pip.Tasks[t].ID); err != nil {
					m.FailTask(pip.Tasks[t].ID, err.Error())
					rerr = err
					result = false
				}
			}
			return
		}
		if len(pip.Chain) > 0 {
			// POST: Chain pipeline
			//       In this this i send only the first task
			fmt.Println("Processing chain pipeline " + pip.ID)

			_, err := m.SendTask(pip.Tasks[pip.Chain[0]].ID)
			if err != nil {
				m.FailTask(pip.Tasks[pip.Chain[0]].ID, err.Error())
				errOnSend = true
				rerr = err
			}

			if errOnSend {
				for _, t := range pip.Chain[1:] {
					m.FailTask(pip.Tasks[t].ID,
						"Task in error a cause to errors with other tasks of the pipeline: "+err.Error())
				}
			}

		} else {
			// POST: Group pipeline or chord pipeline
			//       In this case i can send all tasks to the queue.
			for _, t := range pip.Group {
				if !errOnSend {
					_, err := m.SendTask(pip.Tasks[t].ID)
					if err != nil {
						m.FailTask(pip.Tasks[t].ID, err.Error())
						errOnSend = true
						rerr = err
					}
				} else {
					m.FailTask(pip.Tasks[t].ID,
						"Task in error a cause to errors with other tasks of the pipeline: "+err.Error())
				}
			}

			if errOnSend && len(pip.Chord) > 0 {
				for _, t := range pip.Chord {
					m.FailTask(pip.Tasks[t].ID,
						"Task in error a cause to errors with other tasks of the pipeline: "+err.Error())
				}
			}

		}

		if errOnSend {
			result = false
		}
	}()

	return result, rerr
}

func (m *Mottainai) FailTask(task, reason string) {
	m.Logger.WithFields(logrus.Fields{
		"component": "core",
		"task_id":   task,
		"error":     reason,
	}).Error(reason)
	m.DB.Driver.UpdateTask(task, map[string]interface{}{
		"result": "error",
		"status": "done",
		"output": reason,
	})
}

func (m *Mottainai) processableTask(docID string) error {
	// TODO: Add proper locks to db schema, this is racy
	d := m.DB

	// Check setting if we have to process this.
	if protectOverwrite, _ := d.Driver.GetSettingByKey(setting.SYSTEM_PROTECT_NAMESPACE_OVERWRITE); protectOverwrite.IsDisabled() {
		return nil
	}

	if _, err := d.Driver.GetTask(d.Config, docID); err != nil {
		return errors.New("Failed to get task information while checking if it is processable or not")
	}
	return nil
}

func (m *Mottainai) CreateTask(task *agenttask.Task) error {
	var ans error
	func() {
		db := m.DB
		if task.Queue == "" {
			// Retrieve default queue.
			defaultQueue, _ := db.Driver.GetSettingByKey(
				setting.SYSTEM_TASKS_DEFAULT_QUEUE,
			)

			if defaultQueue.Value == "" {
				task.Queue = "general"
			} else {
				task.Queue = defaultQueue.Value
			}
		}

		docID, err := db.Driver.InsertTask(task)
		if err != nil {
			ans = err
			return
		}

		task.ID = docID
		// Artefacts of the task: <org>/<project>/users/<owner>/<task>
		if key := m.ArtefactsKey(task); key != "" {
			task.ArtefactsKey = key
			if err := db.Driver.UpdateTask(docID, map[string]interface{}{
				"artefacts_key": key,
			}); err != nil {
				ans = err
				return
			}
		}
	}()

	return ans
}

// ArtefactsKey returns the key of the artefacts of the task in the
// tree of the artefacts. It's empty if the project or the owner of the
// task aren't available.
func (m *Mottainai) ArtefactsKey(task *agenttask.Task) string {
	d := m.DB.Driver
	if task.ProjectID == "" || task.Owner == "" || task.ID == "" {
		return ""
	}
	p, err := d.GetProject(task.ProjectID)
	if err != nil || p.ID == "" {
		return ""
	}
	org, err := d.GetOrganization(p.OrgID)
	if err != nil || org.ID == "" {
		return ""
	}
	u, err := d.GetUser(task.Owner)
	if err != nil || u.Name == "" {
		return ""
	}
	return layout.TaskArtefacts(org.Name, p.Name, u.Name, task.ID)
}

func (m *Mottainai) PrepareTaskQueue(task agenttask.Task) (string, error) {
	var ansErr error
	var ansQid string

	func() {
		d := m.DB

		// The queues are per organization: the organization is the one
		// of the project of the task.
		if task.ProjectID == "" {
			ansErr = errors.New("the task " + task.ID + " doesn't belong to a project: " +
				"the queue can't be resolved")
			return
		}
		p, err := d.Driver.GetProject(task.ProjectID)
		if err != nil || p.OrgID == "" {
			ansErr = errors.New("organization of the project " + task.ProjectID + " not found")
			return
		}

		// We need ensure mutual exclusion on queue creation.
		m.Mutex.Lock()
		defer m.Mutex.Unlock()

		// Check if exists the queue
		q, err := d.Driver.GetQueueByOrgName(p.OrgID, task.Queue)
		if err != nil {
			ansErr = errors.New("Failed on retrieve queue data: " + err.Error())
			return

		} else if q.Qid == "" {
			// POST: create the queue
			ct := time.Now().UTC().Format("20060102150405")
			qid, _ := uuid.NewV4()

			_, err = d.Driver.CreateQueue(map[string]interface{}{
				"qid":              qid.String(),
				"name":             task.Queue,
				"organization_id":  p.OrgID,
				"tasks_waiting":    []string{},
				"tasks_inprogress": []string{},
				"creation_date":    ct,
				"update_date":      ct,
			})

			if err != nil {
				ansErr = errors.New("Error on create the task queue: " + err.Error())
				return
			}
			ansQid = qid.String()
		} else {
			ansQid = q.Qid
		}
	}()

	return ansQid, ansErr
}

func (m *Mottainai) SendTask(docID string) (bool, error) {
	result := false
	var err error
	func() {
		d, l, th, config := m.DB, m.Logger, m.TaskHandler, m.Config

		if err := m.processableTask(docID); err != nil {
			m.FailTask(docID, err.Error())
			return
		}

		task, err := d.Driver.GetTask(config, docID)
		if err != nil {
			err = errors.New("Failed to get task information while checking if it is processable or not")
			return
		}

		if !th.Exists(task.Type) {
			err = errors.New("Could not send task: Invalid task type")
			m.FailTask(docID, err.Error())
			return
		}

		qid, err := m.PrepareTaskQueue(task)
		if err != nil {
			fmt.Println("Error on prepare task queue " + err.Error())
			m.FailTask(docID, err.Error())
			return
		}

		// POST: add task to the queue
		err = d.Driver.AddTaskInWaiting2Queue(qid, docID)
		if err != nil {
			err = errors.New("Error on add task in queue: " + err.Error())
			m.FailTask(docID, err.Error())
			return
		}
		fmt.Println(fmt.Sprintf("Added waiting task %s in queue %s.", docID, qid))

		task.ClearBuildLog(config.GetStorage().ArtefactPath)

		l.WithFields(logrus.Fields{
			"component": "core",
			"task_id":   docID,
			"queue":     task.Queue,
		}).Info("Sending task")

		d.Driver.UpdateTask(docID, map[string]interface{}{
			"status": "waiting",
			"result": "none",
		})

		l.WithFields(logrus.Fields{
			"component": "core",
			"task_id":   docID,
			"type":      task.Type,
		}).Debug("Task")

	}()

	return result, err
}

func (m *Mottainai) LoadPlans() {
	c, d, l, config := m.Cron(), m.DB, m.Logger, m.Config
	{
		for _, plan := range d.Driver.AllPlans(config) {
			l.WithFields(logrus.Fields{
				"component": "core",
				"plan_id":   plan.ID,
			}).Debug("Loading plan")
			id := plan.ID
			c.AddFunc(plan.Planned, func() {
				plan, _ := d.Driver.GetPlan(config, id)
				plan.Task.Reset()

				err := m.CreateTask(plan.Task)
				if err != nil {
					fmt.Println(fmt.Sprintf(
						"For plan %s error on create the task: %s",
						plan.ID, err.Error(),
					))
					return
				}

				qid, err := m.PrepareTaskQueue(*plan.Task)
				if err != nil {
					fmt.Println(fmt.Sprintf(
						"For plan %s error on prepare task queue for task %s: %s",
						plan.ID, plan.Task.ID, err.Error()))
				}

				fmt.Println(fmt.Sprintf(
					"For plan %s created task %s for queue %s (%s).",
					plan.ID, plan.Task.ID, qid, plan.Task.Queue))

				_, err = m.SendTask(plan.Task.ID)
				if err != nil {
					fmt.Println(fmt.Sprintf(
						"For plan %s error on send task %s: %s",
						plan.ID, plan.Task.ID, err.Error()))
				}

			})
		}
	}
}

// ReloadCron recreates the scheduler of the plans.
func (m *Mottainai) ReloadCron() {
	m.cronMutex.Lock()
	m.cron.Stop()
	m.cron = cron.New()
	m.cronMutex.Unlock()

	m.LoadPlans()
	m.Cron().Start()
}

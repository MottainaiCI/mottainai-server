/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	guard "github.com/geaaru/rest-guard/pkg/guard"
	specs "github.com/geaaru/rest-guard/pkg/specs"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

const (
	// RestServiceName is the name of the rest-guard service
	// used to reach the Mottainai server.
	RestServiceName = "mottainai"

	// DefaultRetries is the number of retries executed for
	// idempotent requests (GET/HEAD) on network errors or on
	// temporary server errors (429/502/503/504).
	DefaultRetries = 3
	// DefaultRetryIntervalMs is the sleep between two retries.
	DefaultRetryIntervalMs = 500
)

// restRequest describes an HTTP request to execute through rest-guard.
type restRequest struct {
	Method string
	// Full URL of the request (scheme://host/path?query)
	Url    string
	Header http.Header
	// GetBody returns a new reader of the request body. It is called
	// on every attempt. If nil the request is without body.
	GetBody          func() (io.ReadCloser, error)
	ContentLength    int64
	TransferEncoding []string
	// Retry enables retries (only for requests with re-creatable bodies).
	Retry bool
	// NoTimeout disables the client timeout (streaming uploads).
	NoTimeout bool
}

// isTemporaryStatus returns true for the HTTP status codes
// that are considered temporary and that could be retried.
func isTemporaryStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout:
		return true
	}
	return false
}

// respValidator accepts every response except the temporary server
// errors, so that the API error bodies (4xx/5xx JSON) are still
// processed by the callers.
func respValidator(t *specs.RestTicket) (bool, error) {
	if t.Response == nil {
		return false, errors.New("no response received")
	}
	if isTemporaryStatus(t.Response.StatusCode) {
		return false, fmt.Errorf("%s %s: received status %s",
			t.Request.Method, t.Request.URL.Redacted(), t.Response.Status)
	}
	return true, nil
}

// newGuardConfig returns the rest-guard configuration of the client.
func newGuardConfig(config *setting.Config) *specs.RestGuardConfig {
	cfg := specs.NewConfig()
	cfg.UserAgent = "MottainaiCI-Client/" + setting.MOTTAINAI_VERSION
	cfg.ReqsTimeout = 0
	if config != nil && config.GetGeneral() != nil {
		cfg.ReqsTimeout = config.GetGeneral().ClientTimeout
	}
	cfg.InsecureSkipVerify = os.Getenv("INSECURE") == "1"
	return cfg
}

// NewGuard creates the rest-guard instance used by the client
// with the trusted certificate (if defined) and the cookie jar.
func NewGuard(config *setting.Config, trustedCert string, jar *http.CookieJar) (*guard.RestGuard, error) {
	cfg := newGuardConfig(config)
	g, err := guard.NewRestGuard(cfg)
	if err != nil {
		return nil, err
	}

	if trustedCert != "" && !cfg.InsecureSkipVerify {
		rootCAs, _ := x509.SystemCertPool()
		if rootCAs == nil {
			rootCAs = x509.NewCertPool()
		}

		certs, err := os.ReadFile(trustedCert)
		if err != nil {
			return nil, fmt.Errorf("failed to append %q to RootCAs: %s",
				trustedCert, err.Error())
		}

		if ok := rootCAs.AppendCertsFromPEM(certs); !ok {
			fmt.Fprintln(os.Stderr, "No certs appended, using system certs only")
		}

		tr, ok := g.Client.Transport.(*http.Transport)
		if !ok {
			return nil, errors.New("unexpected rest-guard transport")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: rootCAs}
	}

	if jar != nil {
		g.Client.Jar = *jar
	}

	return g, nil
}

// NewRestServices creates the rest-guard services (with and without
// retries) for the base url in input.
func NewRestServices(baseURL string, retries, retryIntervalMs int) (*specs.RestService, *specs.RestService, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, nil, err
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, nil, fmt.Errorf("invalid url %s", baseURL)
	}

	node := specs.NewRestNode(u.Host, u.Host+u.EscapedPath(), u.Scheme == "https")
	node.Schema = u.Scheme

	newService := func(r int) *specs.RestService {
		s := specs.NewRestService(RestServiceName)
		s.AddNode(node)
		s.Retries = r
		s.RetryIntervalMs = retryIntervalMs
		s.RespValidatorCb = respValidator
		return s
	}

	return newService(retries), newService(0), nil
}

func (f *Fetcher) rebuildServices() {
	f.Service, f.serviceNoRetry = nil, nil
	if f.BaseURL == "" {
		return
	}
	s, sNoRetry, err := NewRestServices(f.BaseURL, f.Retries, f.RetryIntervalMs)
	if err == nil {
		f.Service, f.serviceNoRetry = s, sNoRetry
	}
}

// GetGuard returns the rest-guard instance of the client.
func (f *Fetcher) GetGuard() (*guard.RestGuard, error) {
	if f.Guard == nil && f.guardErr == nil {
		f.Guard, f.guardErr = NewGuard(f.Config, f.TrustedCert, f.Jar)
	}
	return f.Guard, f.guardErr
}

// GetService returns the rest-guard service (with retries) of the
// Mottainai server.
func (f *Fetcher) GetService() *specs.RestService { return f.Service }

// SetCookieJar sets the cookie jar used by the client.
func (f *Fetcher) SetCookieJar(jar *http.CookieJar) {
	f.Jar = jar
	if f.Guard != nil {
		if jar != nil {
			f.Guard.Client.Jar = *jar
		} else {
			f.Guard.Client.Jar = nil
		}
	}
}

// SetRetries sets the number of retries and the interval between
// retries used for idempotent requests.
func (f *Fetcher) SetRetries(retries, intervalMs int) {
	f.Retries = retries
	f.RetryIntervalMs = intervalMs
	f.rebuildServices()
}

// serviceForURL returns the service and the path to use for the
// url in input. If the url is not under the BaseURL a new service is
// created for its host.
func (f *Fetcher) serviceForURL(rawURL string, retry bool) (*specs.RestService, string, error) {
	if f.Service != nil {
		prefix := f.Service.Nodes[0].GetUrlPrefix()
		if strings.HasPrefix(rawURL, prefix) {
			if retry {
				return f.Service, rawURL[len(prefix):], nil
			}
			return f.serviceNoRetry, rawURL[len(prefix):], nil
		}
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, "", err
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, "", fmt.Errorf("invalid url %s", rawURL)
	}
	hostPrefix := u.Scheme + "://" + u.Host
	s, sNoRetry, err := NewRestServices(hostPrefix, f.Retries, f.RetryIntervalMs)
	if err != nil {
		return nil, "", err
	}
	path := u.RequestURI()
	if strings.HasPrefix(rawURL, hostPrefix) {
		path = rawURL[len(hostPrefix):]
	}
	if retry {
		return s, path, nil
	}
	return sNoRetry, path, nil
}

// doRequest executes the request through rest-guard. On success the
// caller must call Rip() on the returned ticket to close the response.
func (f *Fetcher) doRequest(r *restRequest) (*specs.RestTicket, error) {
	g, err := f.GetGuard()
	if err != nil {
		return nil, err
	}

	retry := r.Retry && (r.Method == http.MethodGet || r.Method == http.MethodHead)
	service, path, err := f.serviceForURL(r.Url, retry)
	if err != nil {
		return nil, err
	}

	t := service.GetTicket()
	t.RequestBodyCb = func(t *specs.RestTicket) (bool, io.ReadCloser, error) {
		for k, vv := range r.Header {
			t.Request.Header.Del(k)
			for _, v := range vv {
				t.Request.Header.Add(k, v)
			}
		}
		f.setAuthHeader(t.Request)
		if r.TransferEncoding != nil {
			t.Request.TransferEncoding = r.TransferEncoding
		}
		if r.GetBody == nil {
			return false, nil, nil
		}
		body, err := r.GetBody()
		if err != nil {
			return false, nil, err
		}
		t.Request.ContentLength = r.ContentLength
		return true, body, nil
	}

	if _, err = g.CreateRequest(t, r.Method, path); err != nil {
		return nil, err
	}

	if r.NoTimeout {
		// Share the same transport and cookie jar without timeout.
		ng := *g
		ng.Client = &http.Client{
			Transport: g.Client.Transport,
			Jar:       g.Client.Jar,
			Timeout:   0,
		}
		err = ng.Do(t)
	} else {
		err = g.Do(t)
	}
	if err != nil {
		t.Rip()
		return nil, err
	}

	return t, nil
}

// newRestRequestFromHTTP converts an http.Request generated by the
// schema helpers in a restRequest.
func newRestRequestFromHTTP(req *http.Request) *restRequest {
	ans := &restRequest{
		Method:        req.Method,
		Url:           req.URL.String(),
		Header:        req.Header,
		ContentLength: req.ContentLength,
		Retry:         true,
	}

	if req.Body != nil && req.Body != http.NoBody {
		if req.GetBody != nil {
			ans.GetBody = req.GetBody
		} else {
			// Not re-creatable body: only one attempt.
			used := false
			body := req.Body
			ans.Retry = false
			ans.GetBody = func() (io.ReadCloser, error) {
				if used {
					return nil, errors.New("request body already consumed")
				}
				used = true
				return body, nil
			}
		}
	}

	return ans
}

package cubepath

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"mime/multipart"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
)

const (
	// DefaultBaseURL is the default CubePath API base URL.
	DefaultBaseURL = "https://api.cubepath.com"

	// Version is the SDK version.
	Version = "0.24.0"

	defaultUserAgent = "cubepath-sdk-go/" + Version

	// clientHeader names the SDK to the API on every request (REST and GraphQL), whatever User-Agent
	// the caller sets, so the API can tell which clients still use which routes.
	clientHeader = "X-CubePath-Client"
	clientName   = "cubepath-go-sdk/" + Version

	// limitedHeader is set by the API on every answer to a token limited to projects (any status).
	limitedHeader = "X-CubePath-Limited"
)

// Client manages communication with the CubePath API.
type Client struct {
	httpClient *http.Client
	baseURL    string
	apiToken   string
	userAgent  string

	// Retry configuration
	maxRetries   int
	retryWaitMin time.Duration
	retryWaitMax time.Duration

	// Rate limiting
	rateLimiter *rate.Limiter

	// limited is set once any answer carried X-CubePath-Limited (see Limited); it never goes back.
	limited atomic.Bool

	// AI Gateway base URL (separate service)
	aiGatewayBaseURL string

	// Services
	Account       AccountService
	Projects      ProjectService
	SSHKeys       SSHKeyService
	VPS           VPSService
	Baremetal     BaremetalService
	Networks      NetworkService
	FloatingIPs   FloatingIPService
	Firewall      FirewallService
	DNS           DNSService
	LoadBalancer  LoadBalancerService
	CDN           CDNService
	Kubernetes    KubernetesService
	Pricing       PricingService
	DDoS          DDoSService
	AIGateway     AIGatewayService
	NATGateway    NATGatewayService
	ObjectStorage ObjectStorageService

	ManagedDatabases ManagedDatabaseService
	DDoSMitigation   DDoSMitigationService
	CloudAlerts      CloudAlertService
	Transcoder       TranscoderService

	spot SpotService
}

// Spot returns the service of the spot instances: interruption history, capacity and the
// event rules that send the interruption events to a webhook.
func (c *Client) Spot() SpotService {
	return c.spot
}

// ClientOption is a function that configures a Client.
type ClientOption func(*Client)

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(httpClient *http.Client) ClientOption {
	return func(c *Client) {
		c.httpClient = httpClient
	}
}

// WithBaseURL sets a custom API base URL.
func WithBaseURL(baseURL string) ClientOption {
	return func(c *Client) {
		c.baseURL = baseURL
	}
}

// WithUserAgent sets a custom User-Agent header.
func WithUserAgent(userAgent string) ClientOption {
	return func(c *Client) {
		c.userAgent = userAgent
	}
}

// WithMaxRetries sets the maximum number of retries for failed requests.
func WithMaxRetries(max int) ClientOption {
	return func(c *Client) {
		c.maxRetries = max
	}
}

// WithRetryWaitMin sets the minimum wait time between retries.
func WithRetryWaitMin(d time.Duration) ClientOption {
	return func(c *Client) {
		c.retryWaitMin = d
	}
}

// WithRetryWaitMax sets the maximum wait time between retries.
func WithRetryWaitMax(d time.Duration) ClientOption {
	return func(c *Client) {
		c.retryWaitMax = d
	}
}

// WithAIGatewayBaseURL sets a custom base URL for the AI Gateway service.
func WithAIGatewayBaseURL(baseURL string) ClientOption {
	return func(c *Client) {
		c.aiGatewayBaseURL = baseURL
	}
}

// WithRateLimiter sets a custom rate limiter.
func WithRateLimiter(rl *rate.Limiter) ClientOption {
	return func(c *Client) {
		c.rateLimiter = rl
	}
}

// NewClient creates a new CubePath API client.
func NewClient(apiToken string, opts ...ClientOption) (*Client, error) {
	if apiToken == "" {
		return nil, fmt.Errorf("api token is required")
	}

	c := &Client{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 10,
				IdleConnTimeout:     90 * time.Second,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		},
		baseURL:          DefaultBaseURL,
		aiGatewayBaseURL: DefaultAIGatewayBaseURL,
		apiToken:         apiToken,
		userAgent:        defaultUserAgent,
		maxRetries:       3,
		retryWaitMin:     1 * time.Second,
		retryWaitMax:     30 * time.Second,
		rateLimiter:      rate.NewLimiter(rate.Every(100*time.Millisecond), 10), // 10 req/sec
	}

	for _, opt := range opts {
		opt(c)
	}

	// Initialize services
	c.Account = &accountService{client: c}
	c.Projects = &projectService{client: c}
	c.SSHKeys = &sshKeyService{client: c}
	c.VPS = &vpsService{client: c}
	c.Baremetal = &baremetalService{client: c}
	c.Networks = &networkService{client: c}
	c.FloatingIPs = &floatingIPService{client: c}
	c.Firewall = &firewallService{client: c}
	c.DNS = &dnsService{client: c}
	c.LoadBalancer = &loadBalancerService{client: c}
	c.CDN = &cdnService{client: c}
	c.Kubernetes = &kubernetesService{client: c}
	c.Pricing = &pricingService{client: c}
	c.DDoS = &ddosService{client: c}
	c.AIGateway = &aiGatewayService{client: c, baseURL: c.aiGatewayBaseURL}
	c.NATGateway = &natGatewayService{client: c}
	c.ObjectStorage = &objectStorageService{client: c}
	c.ManagedDatabases = &managedDatabaseService{client: c}
	c.DDoSMitigation = &ddosMitigationService{client: c}
	c.CloudAlerts = &cloudAlertService{client: c}
	c.Transcoder = &transcoderService{client: c}
	c.spot = &spotService{client: c}

	return c, nil
}

// newRequest creates a new HTTP request using the default base URL.
func (c *Client) newRequest(ctx context.Context, method, path string, body interface{}) (*http.Request, error) {
	return c.newRequestWithURL(ctx, method, c.baseURL+path, body)
}

type extraHeadersKey struct{}

// withHeader returns a context whose requests carry one more header.
func withHeader(ctx context.Context, name, value string) context.Context {
	merged := map[string]string{name: value}
	if old, ok := ctx.Value(extraHeadersKey{}).(map[string]string); ok {
		for k, v := range old {
			if k != name {
				merged[k] = v
			}
		}
	}
	return context.WithValue(ctx, extraHeadersKey{}, merged)
}

// newIdempotencyKey returns a random UUID v4.
func newIdempotencyKey() (string, error) {
	var b [16]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		return "", fmt.Errorf("failed to generate idempotency key: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

// rawBody is a request body sent as is, with its own Content-Type (a multipart upload).
type rawBody struct {
	contentType string
	data        []byte
}

// newRequestWithURL creates a new HTTP request with a full URL.
func (c *Client) newRequestWithURL(ctx context.Context, method, url string, body interface{}) (*http.Request, error) {

	contentType := "application/json"
	var bodyReader io.Reader
	if raw, ok := body.(*rawBody); ok {
		contentType = raw.contentType
		bodyReader = bytes.NewReader(raw.data)
	} else if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(jsonBody)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+c.apiToken)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set(clientHeader, clientName)
	if extra, ok := ctx.Value(extraHeadersKey{}).(map[string]string); ok {
		for k, v := range extra {
			req.Header.Set(k, v)
		}
	}

	return req, nil
}

// maxRateLimitWait is the longest Retry-After (or backoff) a 429 is retried for. A longer
// wait, such as a daily limit, is returned to the caller instead.
// Limited reports whether the API has told this client that its token is limited to projects: any answer
// (2xx, 4xx or 5xx) carried the X-CubePath-Limited header. It is false until a request has been answered, and
// once true it stays true for the life of the client. With a limited token, a "not found" (404) also means
// "outside the projects of the token", and a request that creates a resource needs an explicit project id
// (without one the API answers 400 project.id_required).
func (c *Client) Limited() bool {
	return c.limited.Load()
}

// notFound is the 404 APIError of a lookup the SDK does by listing (the API has no route for it). With a token
// limited to projects it says so: the resource may exist outside the projects of the token.
func (c *Client) notFound(detail string) *APIError {
	if c.Limited() {
		detail += " (or it is outside the projects this API token is limited to)"
	}
	return &APIError{StatusCode: http.StatusNotFound, Message: http.StatusText(http.StatusNotFound), Detail: detail}
}

// noteLimited records the X-CubePath-Limited header of an answer.
func (c *Client) noteLimited(resp *http.Response) {
	if resp != nil && resp.Header.Get(limitedHeader) != "" {
		c.limited.Store(true)
	}
}

const maxRateLimitWait = 30 * time.Second

// doRequest performs an HTTP request with retry logic.
func (c *Client) doRequest(ctx context.Context, method, path string, body interface{}) (*http.Response, error) {
	if err := validateRequestPath(path); err != nil {
		return nil, err
	}

	var lastErr error
	var nextWait time.Duration

	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			waitTime := c.calculateBackoff(attempt)
			if nextWait > 0 {
				waitTime = nextWait
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(waitTime):
			}
		}

		if err := c.waitRate(ctx); err != nil {
			return nil, err
		}

		req, err := c.newRequest(ctx, method, path, body)
		if err != nil {
			return nil, err
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		c.noteLimited(resp)

		nextWait = 0
		if resp.StatusCode == http.StatusTooManyRequests {
			// Keep the API's own message. Wait as long as Retry-After asks, but give up
			// right away when that is too long or no retries are left.
			apiErr := parseAPIError(resp)
			resp.Body.Close()
			var retryAfter time.Duration
			var ae *APIError
			if errors.As(apiErr, &ae) {
				retryAfter = ae.RetryAfter
			}
			wait, retry := c.rateLimitRetry(attempt, retryAfter)
			if !retry {
				return nil, apiErr
			}
			nextWait = wait
			lastErr = apiErr
			continue
		}

		if c.shouldRetry(resp) {
			resp.Body.Close()
			lastErr = fmt.Errorf("received status %d", resp.StatusCode)
			continue
		}

		return resp, nil
	}

	return nil, fmt.Errorf("max retries exceeded: %w", lastErr)
}

// rateLimitRetry is the wait before the next try of a rate limited attempt (0 the first): the Retry-After
// (or the retryAfterMs of a GraphQL RATE_LIMITED) when there is one, the backoff otherwise. retry is
// false when the caller gets the error instead: no retries left, or a wait over maxRateLimitWait.
func (c *Client) rateLimitRetry(attempt int, retryAfter time.Duration) (wait time.Duration, retry bool) {
	if attempt >= c.maxRetries {
		return 0, false
	}
	wait = retryAfter
	if wait <= 0 {
		wait = c.calculateBackoff(attempt + 1)
	}
	if wait > maxRateLimitWait {
		return 0, false
	}
	return wait, true
}

// shouldRetry determines if a request should be retried.
func (c *Client) shouldRetry(resp *http.Response) bool {
	if resp.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if resp.StatusCode >= 500 {
		return true
	}
	return false
}

// calculateBackoff calculates wait time with exponential backoff and jitter.
func (c *Client) calculateBackoff(attempt int) time.Duration {
	backoff := c.retryWaitMin * time.Duration(math.Pow(2, float64(attempt-1)))
	if backoff > c.retryWaitMax {
		backoff = c.retryWaitMax
	}
	jitter := time.Duration(rand.Int63n(int64(backoff / 2)))
	return backoff + jitter
}

// handleResponse processes the HTTP response.
func (c *Client) handleResponse(resp *http.Response, result interface{}) error {
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp)
	}

	if result == nil {
		return nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body: %w", err)
	}

	if len(body) == 0 {
		return nil
	}

	if err := json.Unmarshal(body, result); err != nil {
		return fmt.Errorf("failed to unmarshal response: %w", err)
	}

	return nil
}

// get performs a GET request.
func (c *Client) get(ctx context.Context, path string, result interface{}) error {
	resp, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.handleResponse(resp, result)
}

// post performs a POST request.
func (c *Client) post(ctx context.Context, path string, body, result interface{}) error {
	resp, err := c.doRequest(ctx, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.handleResponse(resp, result)
}

// waitRate waits for a token of the rate limiter. The limiter refuses with its own error when the wait would pass
// the deadline of ctx, also when the deadline has just passed and ctx is not marked done yet; that refusal is
// context.DeadlineExceeded here (ctx.Err() once ctx knows), so errors.Is(err, context.DeadlineExceeded) holds.
func (c *Client) waitRate(ctx context.Context) error {
	err := c.rateLimiter.Wait(ctx)
	if err != nil && strings.Contains(err.Error(), "would exceed context deadline") {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("%w (%v)", context.DeadlineExceeded, err)
	}
	return err
}

// postOnce performs a POST request exactly once: no retry on 429 or 5xx, so the caller sees the
// API's own error (and its Retry-After). Used for actions that must not be repeated.
func (c *Client) postOnce(ctx context.Context, path string, body, result interface{}) error {
	if err := validateRequestPath(path); err != nil {
		return err
	}
	if err := c.waitRate(ctx); err != nil {
		return err
	}
	req, err := c.newRequest(ctx, http.MethodPost, path, body)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	c.noteLimited(resp)
	defer resp.Body.Close()
	return c.handleResponse(resp, result)
}

// put performs a PUT request.
func (c *Client) put(ctx context.Context, path string, body, result interface{}) error {
	resp, err := c.doRequest(ctx, http.MethodPut, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.handleResponse(resp, result)
}

// patch performs a PATCH request.
func (c *Client) patch(ctx context.Context, path string, body, result interface{}) error {
	resp, err := c.doRequest(ctx, http.MethodPatch, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.handleResponse(resp, result)
}

// del performs a DELETE request.
func (c *Client) del(ctx context.Context, path string) error {
	resp, err := c.doRequest(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp)
	}
	return nil
}

// delWithResult performs a DELETE request and decodes the response body.
func (c *Client) delWithResult(ctx context.Context, path string, result interface{}) error {
	resp, err := c.doRequest(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return c.handleResponse(resp, result)
}

// postFile performs a multipart/form-data POST with one file part named field.
func (c *Client) postFile(ctx context.Context, path, field, fileName string, content []byte, result interface{}) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile(field, fileName)
	if err != nil {
		return err
	}
	if _, err := part.Write(content); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.post(ctx, path, &rawBody{contentType: w.FormDataContentType(), data: buf.Bytes()}, result)
}

// getRaw performs a GET request and returns the raw response body.
func (c *Client) getRaw(ctx context.Context, path string) ([]byte, error) {
	resp, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseAPIError(resp)
	}

	return io.ReadAll(resp.Body)
}

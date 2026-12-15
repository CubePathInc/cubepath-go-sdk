package cubepath

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// graphQLRequest is the body of a POST /graphql call.
type graphQLRequest struct {
	Query     string                 `json:"query"`
	Variables map[string]interface{} `json:"variables,omitempty"`
}

// graphQLError is one entry of the "errors" list of a GraphQL response.
type graphQLError struct {
	Message    string `json:"message"`
	Extensions struct {
		Code         string `json:"code"`
		Reason       string `json:"reason"`
		RetryAfterMs int64  `json:"retryAfterMs"`
	} `json:"extensions"`
}

// graphQLStatus maps an extensions.code to the HTTP status the REST API answered with for the same
// failure, so IsNotFound, IsRateLimited and IsBadRequest keep working. A code the SDK does not know
// is a bad request, as before.
var graphQLStatus = map[string]int{
	"UNAUTHENTICATED":     http.StatusUnauthorized,
	"FORBIDDEN":           http.StatusForbidden,
	"NOT_FOUND":           http.StatusNotFound,
	"BAD_USER_INPUT":      http.StatusBadRequest,
	"QUERY_TOO_COMPLEX":   http.StatusBadRequest,
	"RATE_LIMITED":        http.StatusTooManyRequests,
	"METRICS_UNAVAILABLE": http.StatusServiceUnavailable,
	"INTERNAL_ERROR":      http.StatusInternalServerError,
}

// graphQL runs a query against POST /graphql and decodes its "data" object into result.
//
// Metrics (VPS, baremetal, NAT gateways, CDN, DDoS, Kubernetes...) are only served through GraphQL. A
// GraphQL error is returned as an *APIError whose StatusCode is the one of its extensions.code (NOT_FOUND
// is 404, FORBIDDEN 403, RATE_LIMITED 429 with RetryAfter...), Code and Reason carry the code and the
// extensions.reason of the first error. A GraphQL error comes in an HTTP 200, and it is retried as doRequest
// retries the HTTP status it maps to (graphQLRetry): RATE_LIMITED as a 429, INTERNAL_ERROR and
// METRICS_UNAVAILABLE as a 5xx; any other error is returned on the first answer. The call is never retried
// over REST.
func (c *Client) graphQL(ctx context.Context, query string, variables map[string]interface{}, result interface{}) error {
	for attempt := 0; ; attempt++ {
		var envelope struct {
			Data   json.RawMessage `json:"data"`
			Errors []graphQLError  `json:"errors"`
		}
		if err := c.post(ctx, "/graphql", &graphQLRequest{Query: query, Variables: variables}, &envelope); err != nil {
			return err
		}
		if len(envelope.Errors) > 0 {
			apiErr := graphQLAPIError(envelope.Errors)
			wait, retry := c.graphQLRetry(attempt, apiErr)
			if !retry {
				return apiErr
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			continue
		}
		if result == nil || len(envelope.Data) == 0 {
			return nil
		}
		if err := json.Unmarshal(envelope.Data, result); err != nil {
			return fmt.Errorf("failed to unmarshal GraphQL data: %w", err)
		}
		return nil
	}
}

// graphQLRetry is the wait before the next try of a GraphQL answer that failed with apiErr on attempt (0 the
// first), the one doRequest has for the same HTTP status. RATE_LIMITED (429) waits its retryAfterMs, or the
// backoff without it, unless that is over maxRateLimitWait (rateLimitRetry). INTERNAL_ERROR (500) and
// METRICS_UNAVAILABLE (503) wait the backoff: the REST routes the SDK read before answered the same failure
// with a 5xx, and doRequest retried it. Every GraphQL request of the SDK is a query, so a retry changes
// nothing. retry is false when the caller gets apiErr instead: no retries left, or an error of the request
// itself (the 4xx of REST).
func (c *Client) graphQLRetry(attempt int, apiErr *APIError) (wait time.Duration, retry bool) {
	switch {
	case apiErr.StatusCode == http.StatusTooManyRequests:
		return c.rateLimitRetry(attempt, apiErr.RetryAfter)
	case apiErr.IsServerError() && attempt < c.maxRetries:
		return c.calculateBackoff(attempt + 1), true
	}
	return 0, false
}

// graphQLAPIError is the *APIError of the errors of a GraphQL answer: the status, code, reason and
// retryAfterMs of the first, the messages of all.
func graphQLAPIError(errs []graphQLError) *APIError {
	first := errs[0]
	status := http.StatusBadRequest
	if s, ok := graphQLStatus[first.Extensions.Code]; ok {
		status = s
	}
	messages := make([]string, 0, len(errs))
	for _, e := range errs {
		messages = append(messages, e.Message)
	}
	apiErr := &APIError{
		StatusCode: status,
		Message:    "GraphQL error",
		Detail:     strings.Join(messages, "; "),
		Code:       first.Extensions.Code,
		Reason:     first.Extensions.Reason,
	}
	if first.Extensions.RetryAfterMs > 0 {
		apiErr.RetryAfter = time.Duration(first.Extensions.RetryAfterMs) * time.Millisecond
	}
	return apiErr
}

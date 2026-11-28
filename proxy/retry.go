package proxy

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-kratos/feature"
	config "github.com/go-kratos/gateway/api/gateway/config/v1"
	"github.com/go-kratos/gateway/proxy/condition"
)

var (
	retryFeature = feature.MustRegister("gw:Retry", true)
)

type retryStrategy struct {
	attempts           int
	timeout            time.Duration
	perTryTimeout      time.Duration
	conditions         []condition.Condition
	allowNonIdempotent bool
}

func calcTimeout(endpoint *config.Endpoint) time.Duration {
	var timeout time.Duration
	if endpoint.Timeout != nil {
		timeout = endpoint.Timeout.AsDuration()
	}
	if timeout <= 0 {
		timeout = time.Second
	}
	return timeout
}

func calcAttempts(endpoint *config.Endpoint) int {
	if endpoint.Retry == nil {
		return 1
	}
	if endpoint.Retry.Attempts == 0 {
		return 1
	}
	return int(endpoint.Retry.Attempts)
}

func calcPerTryTimeout(endpoint *config.Endpoint) time.Duration {
	var perTryTimeout time.Duration
	if endpoint.Retry != nil && endpoint.Retry.PerTryTimeout != nil {
		perTryTimeout = endpoint.Retry.PerTryTimeout.AsDuration()
	} else if endpoint.Timeout != nil {
		perTryTimeout = endpoint.Timeout.AsDuration()
	}
	if perTryTimeout <= 0 {
		perTryTimeout = time.Second
	}
	return perTryTimeout
}

// calcAllowNonIdempotent reports whether the endpoint explicitly allows
// re-executing one-shot (non-idempotent) operations.
func calcAllowNonIdempotent(endpoint *config.Endpoint) bool {
	return endpoint.Retry != nil && endpoint.Retry.AllowNonIdempotent
}

// isIdempotentMethod reports whether the HTTP method is idempotent as defined
// by RFC 9110 section 9.2.2: GET, HEAD, OPTIONS and TRACE are safe, PUT and
// DELETE are idempotent. Any other method (POST, PATCH, ...) denotes a
// one-shot operation that must not be re-executed once forwarded upstream.
func isIdempotentMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

func prepareRetryStrategy(e *config.Endpoint) (*retryStrategy, error) {
	if e.Stream && e.Retry != nil {
		return nil, errors.New("cannot configure retry strategy for stream endpoints")
	}
	strategy := &retryStrategy{
		attempts:           calcAttempts(e),
		timeout:            calcTimeout(e),
		perTryTimeout:      calcPerTryTimeout(e),
		allowNonIdempotent: calcAllowNonIdempotent(e),
	}
	conditions, err := parseRetryConditon(e)
	if err != nil {
		return nil, err
	}
	strategy.conditions = conditions
	return strategy, nil
}

func parseRetryConditon(endpoint *config.Endpoint) ([]condition.Condition, error) {
	if endpoint.Retry == nil {
		return []condition.Condition{}, nil
	}
	return condition.ParseConditon(endpoint.Retry.Conditions...)
}

func judgeRetryRequired(conditions []condition.Condition, resp *http.Response) bool {
	return condition.JudgeConditons(conditions, resp, false)
}

func defaultAttemptTimeoutContext(ctx context.Context, _ *http.Request, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, timeout)
}

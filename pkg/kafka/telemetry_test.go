package kafka

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
)

func TestKafkaMetricResult(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{{nil, "success"}, {context.DeadlineExceeded, "timeout"}, {kgo.ErrRecordTimeout, "timeout"}, {fmt.Errorf("publish: %w", kerr.RequestTimedOut), "timeout"}, {errors.New("failure"), "error"}} {
		if got := result(tc.err); got != tc.want {
			t.Errorf("result(%v) = %s; want %s", tc.err, got, tc.want)
		}
	}
}

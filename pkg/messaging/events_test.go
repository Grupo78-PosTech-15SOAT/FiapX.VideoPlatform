package messaging

import (
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestRoutingKeyForStatus(t *testing.T) {
	cases := map[string]string{
		StatusDone:       RKVideoDone,
		StatusFailed:     RKVideoFailed,
		StatusProcessing: RKVideoProcessing,
	}
	for status, want := range cases {
		if got := RoutingKeyForStatus(status); got != want {
			t.Errorf("RoutingKeyForStatus(%s) = %s, esperado %s", status, got, want)
		}
	}
}

func TestAttemptFromHeaders(t *testing.T) {
	cases := []struct {
		h    amqp.Table
		want int
	}{
		{nil, 0},
		{amqp.Table{HeaderAttempt: int32(2)}, 2},
		{amqp.Table{HeaderAttempt: int64(3)}, 3},
		{amqp.Table{HeaderAttempt: "x"}, 0},
	}
	for _, tc := range cases {
		if got := AttemptFromHeaders(tc.h); got != tc.want {
			t.Errorf("AttemptFromHeaders(%v) = %d, esperado %d", tc.h, got, tc.want)
		}
	}
}

package main

import (
	"errors"
	"net"
	"syscall"
	"testing"
)

func TestListenWithRetry(t *testing.T) {
	for _, tc := range []struct {
		cause          error
		failures, want int
	}{
		{syscall.EADDRNOTAVAIL, 2, 3}, {syscall.EADDRNOTAVAIL, 5, 3}, {syscall.EADDRINUSE, 2, 1},
	} {
		calls := 0
		_, err := listenWithRetry("test", func(network, addr string) (net.Listener, error) {
			calls++
			if calls <= tc.failures {
				return nil, &net.OpError{Op: "listen", Err: tc.cause}
			}
			return nil, nil
		}, 3, 0)
		if calls != tc.want || (calls > tc.failures && err != nil) || (calls <= tc.failures && !errors.Is(err, tc.cause)) {
			t.Fatal(tc, calls, err)
		}
	}
}

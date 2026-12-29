package extension

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"testing"

	"github.com/tomatemozzarella/spoolman-connect/internal/spoolmanapi"
)

func TestFailureReasonReportsCauseWithoutSensitiveDetails(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{spoolmanapi.HTTPError{Status: 503}, "reason=upstream_http status=503"},
		{&net.OpError{Op: "dial", Err: &net.DNSError{Name: "internal.example"}}, "reason=dns"},
		{&net.OpError{Op: "dial", Err: errors.New("internal address")}, `reason=network operation="dial"`},
		{context.DeadlineExceeded, "reason=timeout"},
		{io.ErrUnexpectedEOF, "reason=connection_interrupted"},
		{spoolmanapi.DecodeError{Err: io.EOF}, "reason=invalid_response"},
		{&os.PathError{Op: "open", Path: "/private/path", Err: os.ErrPermission}, "reason=permission_denied"},
	}
	for _, tt := range tests {
		if got := failureReason(fmt.Errorf("private context: %w", tt.err)); got != tt.want {
			t.Errorf("failureReason() = %q, want %q", got, tt.want)
		}
	}
}

package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"

	"github.com/tomatemozzarella/spoolman-connect/internal/spoolmanapi"
)

// Log stable classifications without including URLs, paths, or response bodies.
func logFailure(event string, err error, details string, args ...any) {
	log.Printf("Spoolman event=%s %s %s", event, failureReason(err), fmt.Sprintf(details, args...))
}

func failureReason(err error) string {
	var upstream spoolmanapi.HTTPError
	var response spoolmanapi.DecodeError
	var address *net.DNSError
	var network *net.OpError
	var certificate *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var syntax *json.SyntaxError
	var shape *json.UnmarshalTypeError
	var file *os.PathError
	var link *os.LinkError
	switch {
	case errors.As(err, &upstream):
		return fmt.Sprintf("reason=upstream_http status=%d", upstream.Status)
	case errors.Is(err, context.Canceled):
		return "reason=canceled"
	case errors.As(err, &address):
		return "reason=dns"
	case errors.As(err, &certificate), errors.As(err, &record):
		return "reason=tls"
	case errors.Is(err, context.DeadlineExceeded):
		return "reason=timeout"
	case errors.As(err, &response):
		return "reason=invalid_response"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "reason=connection_interrupted"
	case errors.As(err, &network):
		return fmt.Sprintf("reason=network operation=%q", network.Op)
	case errors.As(err, &syntax), errors.As(err, &shape):
		return "reason=invalid_json"
	case errors.Is(err, os.ErrPermission):
		return "reason=permission_denied"
	case errors.Is(err, os.ErrNotExist):
		return "reason=file_missing"
	case errors.As(err, &file):
		return fmt.Sprintf("reason=filesystem operation=%q", file.Op)
	case errors.As(err, &link):
		return fmt.Sprintf("reason=filesystem operation=%q", link.Op)
	default:
		return "reason=unexpected"
	}
}

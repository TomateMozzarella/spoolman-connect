package extension

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
)

func trackingFrame(device, kind, path string) json.RawMessage {
	data, _ := json.Marshal(map[string]string{"path": path})
	raw, _ := json.Marshal(event.Envelope{Subject: "device:" + device, Type: kind, Data: data})
	return raw
}

func TestTrackingWindowFiltersAndCoalescesPrinterSignals(t *testing.T) {
	signal := trackingWindow(busapi.Window{Resync: true, Events: []json.RawMessage{
		trackingFrame("job", event.TypeDeviceJobSettled, ""),
	}, Telemetry: []json.RawMessage{
		trackingFrame("temperature", event.TypeDeviceTelemetrySampled, "/temperature/nozzle"),
		trackingFrame("progress", event.TypeDeviceTelemetrySampled, "/job/progress"),
		trackingFrame("counter", event.TypeDeviceTelemetrySampled, "/tools/0.1/odometer_e"),
		trackingFrame("job", event.TypeDeviceTelemetrySampled, "/tools/0/odometer_e"),
	}})
	if !signal.reconcile || len(signal.devices) != 2 || !signal.devices["job"] {
		t.Fatalf("unexpected signal: %+v", signal)
	}
	if urgent, exists := signal.devices["counter"]; !exists || urgent {
		t.Fatalf("counter update was missing or urgent: %+v", signal)
	}
}

type controlledTrackingFeed chan busapi.Window

func (feed controlledTrackingFeed) Subscribe(ctx context.Context, _ busapi.SubscribeParams, read func(busapi.Window) error) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case window := <-feed:
			if err := read(window); err != nil {
				return err
			}
		}
	}
}

type observedTrackingFleet struct {
	listed chan struct{}
	read   chan string
}

func (f observedTrackingFleet) List(context.Context, deviceapi.ListParams) (deviceapi.Page, error) {
	f.listed <- struct{}{}
	return deviceapi.Page{}, nil
}
func (f observedTrackingFleet) Get(_ context.Context, query deviceapi.GetParams) (deviceapi.Device, error) {
	f.read <- query.ID
	return deviceapi.Device{ID: query.ID}, nil
}

func TestTrackingSamplesEventPrinterAndReconcilesOnGap(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	feed := make(controlledTrackingFeed, 4)
	fleet := observedTrackingFleet{listed: make(chan struct{}, 8), read: make(chan string, 8)}
	m := &module{trackingFeed: feed, fleet: fleet}
	m.spool.Store(&spoolman{})
	done := make(chan struct{})
	go func() { defer close(done); m.follow(ctx) }()
	defer func() { cancel(); <-done }()
	waitList := func() {
		t.Helper()
		select {
		case <-fleet.listed:
		case <-time.After(4 * time.Second):
			t.Fatal("fleet reconciliation did not run")
		}
	}
	waitList()
	feed <- busapi.Window{}
	waitList()
	feed <- busapi.Window{Events: []json.RawMessage{trackingFrame("specific", event.TypeDeviceJobSettled, "")}}
	select {
	case id := <-fleet.read:
		if id != "specific" {
			t.Fatalf("sampled unexpected printer %q", id)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("event did not trigger a targeted sample")
	}
	feed <- busapi.Window{Resync: true}
	waitList()
}

type blockingTrackingFleet struct {
	observedTrackingFleet
	release <-chan struct{}
}

func (f blockingTrackingFleet) Get(ctx context.Context, query deviceapi.GetParams) (deviceapi.Device, error) {
	f.read <- query.ID
	if query.ID == "slow" {
		select {
		case <-f.release:
		case <-ctx.Done():
			return deviceapi.Device{}, ctx.Err()
		}
	}
	return deviceapi.Device{ID: query.ID}, nil
}

func TestSlowTrackingPrinterDoesNotDelayAnotherEvent(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	feed := make(controlledTrackingFeed, 4)
	observed := observedTrackingFleet{listed: make(chan struct{}, 8), read: make(chan string, 8)}
	release := make(chan struct{})
	fleet := blockingTrackingFleet{observed, release}
	m := &module{trackingFeed: feed, fleet: fleet}
	m.spool.Store(&spoolman{})
	done := make(chan struct{})
	go func() { defer close(done); m.follow(ctx) }()
	defer func() { cancel(); <-done }()
	receive := func(ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(4 * time.Second):
			t.Fatal("fleet list did not run")
		}
	}
	receive(fleet.listed)
	feed <- busapi.Window{}
	receive(fleet.listed)
	for _, id := range []string{"slow", "fast"} {
		feed <- busapi.Window{Events: []json.RawMessage{trackingFrame(id, event.TypeDeviceJobSettled, "")}}
		select {
		case got := <-fleet.read:
			if got != id {
				t.Fatalf("read %q, want %q", got, id)
			}
		case <-time.After(4 * time.Second):
			t.Fatalf("printer %q was blocked", id)
		}
	}
	close(release)
}

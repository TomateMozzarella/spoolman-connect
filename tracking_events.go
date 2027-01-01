package main

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/busapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/deviceapi"
	"github.com/prusa3d/prusa-connect/sdk/event"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

type trackingFeed interface {
	Subscribe(context.Context, busapi.SubscribeParams, func(busapi.Window) error) error
}

type trackingConnection struct{ *wirerpc.Conn }

func (c trackingConnection) Subscribe(ctx context.Context, params busapi.SubscribeParams, read func(busapi.Window) error) error {
	return busapi.Subscribe(ctx, c.Conn, params, read)
}

var trackingEvents = []string{
	event.TypeDeviceTelemetrySampled, event.TypeDeviceStateChanged, event.TypeDeviceIssuesChanged, event.TypeDevicePresenceChanged,
	event.TypeDeviceArrived, event.TypeDeviceDeparted, event.TypeDeviceRecordChanged, event.TypeDeviceJobStarted, event.TypeDeviceJobSettled,
}

const trackingInterval = 10 * time.Second
const trackingReconcileInterval = time.Minute
const trackingDeviceLimit = 256

type trackingSignal struct {
	devices   map[string]bool // true requests an immediate sample
	connected bool
	reconcile bool
}

func trackingWindow(window busapi.Window) trackingSignal {
	signal := trackingSignal{connected: true, reconcile: window.Resync, devices: make(map[string]bool)}
	for _, group := range [][]json.RawMessage{window.Events, window.Telemetry} {
		for _, raw := range group {
			var envelope event.Envelope
			if json.Unmarshal(raw, &envelope) != nil {
				continue
			}
			origin, err := event.ParseOrigin(envelope.Subject)
			if err != nil || origin.Kind() != event.KindDevice {
				continue
			}
			switch envelope.Type {
			case event.TypeDeviceStateChanged, event.TypeDeviceIssuesChanged, event.TypeDevicePresenceChanged, event.TypeDeviceArrived, event.TypeDeviceDeparted, event.TypeDeviceRecordChanged, event.TypeDeviceJobStarted, event.TypeDeviceJobSettled:
				signal.devices[origin.ID()] = true
			case event.TypeDeviceTelemetrySampled:
				var sample struct {
					Path string `json:"path"`
				}
				if json.Unmarshal(envelope.Data, &sample) != nil {
					continue
				}
				switch {
				case sample.Path == connectorapi.JobIDPath, sample.Path == connectorapi.JobStatePath,
					strings.HasSuffix(sample.Path, "/"+connectorapi.OdometerID),
					strings.HasSuffix(sample.Path, "/"+connectorapi.MaterialInstanceUUID),
					strings.HasSuffix(sample.Path, "/"+connectorapi.OdometerE):
					// A printer can publish the same telemetry value repeatedly.
					// Durable job/state events bypass this rate limit instead.
					if _, queued := signal.devices[origin.ID()]; !queued {
						signal.devices[origin.ID()] = false
					}
				}
			}
			if len(signal.devices) > trackingDeviceLimit {
				signal.devices = nil
				signal.reconcile = true
				return signal
			}
		}
	}
	return signal
}

func forwardTrackingEvents(ctx context.Context, feed trackingFeed, signals chan<- trackingSignal) {
	send := func(signal trackingSignal) error {
		select {
		case signals <- signal:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var cursor string
	for ctx.Err() == nil {
		connected := false
		err := feed.Subscribe(ctx, busapi.SubscribeParams{Types: trackingEvents, Resume: cursor, IntervalMS: 1000}, func(window busapi.Window) error {
			signal := trackingWindow(window)
			signal.reconcile = signal.reconcile || !connected
			if err := send(signal); err != nil {
				return err
			}
			if !connected {
				log.Print("Spoolman event=tracking_stream_connected")
			}
			connected = true
			if window.Cursor != "" {
				cursor = window.Cursor
			}
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		if connected {
			if send(trackingSignal{reconcile: true}) != nil {
				return
			}
		}
		if err != nil {
			logFailure("tracking_stream_unavailable", err, "")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

const trackingParallelPrinters = 4

type trackingRequest struct {
	urgent   bool
	snapshot *deviceapi.Device
	observed time.Time
}

type trackingCompletion struct {
	id    string
	spool *spoolman
	sweep bool
}

type trackingFleetSnapshot struct {
	spool    *spoolman
	devices  []deviceapi.Device
	observed time.Time
}

func (m *module) follow(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	var workers sync.WaitGroup
	defer func() { cancel(); workers.Wait() }()
	var signals <-chan trackingSignal
	if m.trackingFeed != nil {
		ch := make(chan trackingSignal, 16)
		workers.Go(func() { forwardTrackingEvents(ctx, m.trackingFeed, ch) })
		signals = ch
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	pending := make(map[string]trackingRequest)
	active := make(map[string]bool)
	last := make(map[string]time.Time)
	remaining := make(map[string]bool)
	completed := make(chan trackingCompletion, trackingParallelPrinters)
	fleets := make(chan trackingFleetSnapshot, 1)
	var spool, listing *spoolman
	var connected, reconcile bool
	var swept time.Time
	for {
		if current := m.spool.Load(); current != spool {
			spool = current
			clear(pending)
			clear(remaining)
			clear(last)
			swept = time.Time{}
			reconcile = true
		}
		select {
		case <-ctx.Done():
			return
		case <-m.trackingWake:
			reconcile = true
		case signal := <-signals:
			connected = signal.connected
			reconcile = reconcile || signal.reconcile
			for id, urgent := range signal.devices {
				if _, queued := pending[id]; !queued && len(pending) >= trackingDeviceLimit {
					reconcile = true
					continue
				}
				pending[id] = trackingRequest{urgent: pending[id].urgent || urgent}
			}
		case finished := <-completed:
			delete(active, finished.id)
			if finished.spool == spool && finished.sweep {
				delete(remaining, finished.id)
				if len(remaining) == 0 {
					swept = time.Now()
				}
			}
		case fleet := <-fleets:
			listing = nil
			if fleet.spool == spool {
				for i := range fleet.devices {
					device := &fleet.devices[i]
					if device.Retired || device.ID == "" {
						continue
					}
					remaining[device.ID] = true
					if request, exists := pending[device.ID]; exists {
						request.urgent = true
						pending[device.ID] = request
					} else {
						pending[device.ID] = trackingRequest{urgent: true, snapshot: device, observed: fleet.observed}
					}
				}
				if len(remaining) == 0 {
					swept = time.Now()
				}
			}
		case <-ticker.C:
		}
		if spool == nil || spool.invalid || spool != m.spool.Load() {
			continue
		}
		interval := trackingInterval
		if connected {
			interval = trackingReconcileInterval
		}
		now := time.Now()
		if listing == nil && len(remaining) == 0 && (reconcile || now.Sub(swept) >= interval) {
			listing = spool
			reconcile = false
			current := spool
			workers.Go(func() {
				rpc, stop := context.WithTimeout(ctx, trackingInterval)
				defer stop()
				observed := time.Now()
				devices, err := m.devices(rpc, "")
				if err != nil && ctx.Err() == nil {
					logFailure("device_list_failed", err, "source=tracking")
				}
				select {
				case fleets <- trackingFleetSnapshot{current, devices, observed}:
				case <-ctx.Done():
				}
				if err == nil {
					cleanup, stop := context.WithTimeout(ctx, 30*time.Second)
					defer stop()
					m.checkRetiredPrinters(cleanup, current, devices)
				}
			})
		}
		for id, request := range pending {
			if len(active) >= trackingParallelPrinters {
				break
			}
			if active[id] || (!request.urgent && now.Sub(last[id]) < trackingInterval) {
				continue
			}
			delete(pending, id)
			if !request.observed.After(last[id]) {
				request.snapshot = nil
			}
			last[id] = now
			active[id] = true
			work := trackingCompletion{id, spool, remaining[id]}
			workers.Go(func() {
				m.samplePrinter(ctx, work.spool, work.id, request)
				select {
				case completed <- work:
				case <-ctx.Done():
				}
			})
		}
	}
}

func (m *module) samplePrinter(ctx context.Context, s *spoolman, id string, request trackingRequest) {
	started := request.observed.UnixNano()
	device := request.snapshot
	if device == nil {
		started = time.Now().UnixNano()
		rpc, cancel := context.WithTimeout(ctx, trackingInterval)
		defer cancel()
		current, err := m.fleet.Get(rpc, deviceapi.GetParams{ID: id})
		if err != nil {
			if ctx.Err() == nil {
				logFailure("tracking_device_read_failed", err, "device=%q", id)
			}
			return
		}
		device = &current
	}
	if device.ID == id && device.Retired {
		m.pruneRetiredPrinter(ctx, s, id)
		return
	}
	if device.ID == id {
		m.samplePositions(ctx, s, []deviceapi.Device{*device}, started)
	}
}

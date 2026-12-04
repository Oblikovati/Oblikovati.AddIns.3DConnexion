// SPDX-License-Identifier: GPL-2.0-only

// Package bridge wires the SpaceMouse to the host: it opens the device, turns its motion
// into camera frames (package navigate), and pushes them to the viewport over the API. It
// is cgo-free — the host transport is an injected [HostCaller] and the device an injected
// [device.Opener] — so it is fully unit-testable with a fake host and a fake device.
package bridge

import (
	"log/slog"
	"sync"

	"oblikovati.org/api/client"
	"oblikovati.org/api/wire"
	"oblikovati.org/spacemouse/device"
	"oblikovati.org/spacemouse/navigate"
)

// HostCaller is the transport the engine talks to the host through — matching the
// [client.Caller] contract, supplied by the cgo/WASM shell at Activate or a fake in tests.
type HostCaller interface {
	Call(method string, req []byte) ([]byte, error)
}

// Engine drives the viewport camera from a 3Dconnexion SpaceMouse. It owns the device read
// loop; the host owns the camera. State guarded by mu is shared between the read-loop
// goroutine and the host's Notify goroutine.
type Engine struct {
	host HostCaller
	api  *client.Client
	open device.Opener

	mu          sync.Mutex
	enabled     bool            // navigation on/off (the Toggle command)
	sensIdx     int             // index into sensitivityPresets
	tuning      Tuning          // current 6-DOF speed scales and axis flags
	savedTuning Tuning          // snapshot captured on TaskPanel open/apply for Cancel
	cfg         navigate.Config // derived navigate.Config cached for onSample
	panelOpen   bool            // whether the 6-DOF Settings TaskPanel is open
	invalidCtrl string          // control ID holding an unparsable edit, if any
	invalidMsg  string          // inline validation message for invalidCtrl
	dev         device.Device   // open device, nil when not running
	done        chan struct{}   // closed to stop the read loop

	// cur caches the camera during one gesture so the engine reads view.getCamera once
	// per gesture and integrates locally; reset to nil at rest. Touched only by the read
	// loop goroutine, so it needs no lock.
	cur *navigate.Frame
}

// NewEngine binds a new [Engine] to the host transport and device opener, starting enabled
// at medium (1.0x) sensitivity.
//
//	eng := bridge.NewEngine(caller, device.Open)
func NewEngine(host HostCaller, open device.Opener) *Engine {
	tuning := DefaultTuning()
	return &Engine{
		host:        host,
		api:         client.New(host),
		open:        open,
		enabled:     true,
		sensIdx:     defaultSensitivity,
		tuning:      tuning,
		savedTuning: tuning,
		cfg:         tuning.Config(),
	}
}

// Setup registers the View ▸ Navigation ribbon commands and starts the device read loop.
// Run it off the host's session goroutine so outbound RPC calls do not block Activate.
//
//	go func() { _ = eng.Setup() }()
func (e *Engine) Setup() error {
	if err := e.registerCommands(); err != nil {
		return err
	}
	e.startDevice()
	return nil
}

// Config returns a thread-safe snapshot of the active [navigate.Config].
//
//	cfg := eng.Config()
func (e *Engine) Config() navigate.Config {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// Tuning returns a thread-safe snapshot of the active 6-DOF [Tuning].
//
//	tuning := eng.Tuning()
func (e *Engine) Tuning() Tuning {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.tuning
}

func (e *Engine) startDevice() {
	dev, err := e.open()
	if err != nil {
		slog.Warn("spacemouse: device unavailable", "err", err)
		return
	}
	done := make(chan struct{})
	e.mu.Lock()
	e.dev, e.done = dev, done
	e.mu.Unlock()
	go e.run(dev, done)
}

func (e *Engine) run(dev device.Device, done chan struct{}) {
	samples := dev.Samples()
	for {
		select {
		case <-done:
			return
		case s, ok := <-samples:
			if !ok {
				return
			}
			e.onSample(s)
		}
	}
}

func (e *Engine) onSample(s device.MotionSample) {
	e.mu.Lock()
	enabled, cfg := e.enabled, e.cfg
	e.mu.Unlock()
	if !enabled || s.IsZero() {
		e.cur = nil
		return
	}
	frame, ok := e.gestureFrame()
	if !ok {
		return
	}
	next := navigate.Apply(frame, s, cfg)
	e.cur = &next
	e.pushCamera(next)
}

func (e *Engine) gestureFrame() (navigate.Frame, bool) {
	if e.cur != nil {
		return *e.cur, true
	}
	cam, err := e.api.View().Camera()
	if err != nil {
		slog.Warn("spacemouse: read camera failed", "err", err)
		return navigate.Frame{}, false
	}
	return frameFromWire(cam), true
}

func (e *Engine) pushCamera(f navigate.Frame) {
	if _, err := e.api.View().SetCamera(wire.SetCameraArgs{
		Eye: f.Eye, Target: f.Target, Up: f.Up, FOV: f.FOV,
	}); err != nil {
		slog.Warn("spacemouse: set camera failed", "err", err)
	}
}

func frameFromWire(c wire.CameraView) navigate.Frame {
	return navigate.Frame{Eye: c.Eye, Target: c.Target, Up: c.Up, FOV: c.FOV}
}

// Stop terminates the device read loop and closes the hardware handle. Safe to call
// repeatedly on Deactivate.
//
//	eng.Stop()
func (e *Engine) Stop() {
	e.mu.Lock()
	dev, done := e.dev, e.done
	e.dev, e.done = nil, nil
	e.panelOpen = false
	e.mu.Unlock()
	if done != nil {
		close(done)
	}
	if dev != nil {
		_ = dev.Close()
	}
}

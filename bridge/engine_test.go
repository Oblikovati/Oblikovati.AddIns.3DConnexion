// SPDX-License-Identifier: GPL-2.0-only

package bridge

import (
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/spacemouse/device"
)

// fakeHost is a named test fake for HostCaller that records outbound wire calls and
// serves canned JSON replies or per-method errors without a live host session.
type fakeHost struct {
	mu    sync.Mutex
	calls []hostCall
	reply map[string][]byte
	errs  map[string]error
}

type hostCall struct {
	method string
	req    []byte
}

func newFakeHost() *fakeHost {
	return &fakeHost{
		reply: map[string][]byte{wire.MethodViewGetCamera: cameraReply()},
		errs:  map[string]error{},
	}
}

func (h *fakeHost) Call(method string, req []byte) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, hostCall{method: method, req: append([]byte(nil), req...)})
	if err, ok := h.errs[method]; ok && err != nil {
		return nil, err
	}
	if r, ok := h.reply[method]; ok {
		return r, nil
	}
	return []byte(`{"ok":true}`), nil
}

func (h *fakeHost) countOf(method string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, c := range h.calls {
		if c.method == method {
			n++
		}
	}
	return n
}

func (h *fakeHost) callsOf(method string) []hostCall {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []hostCall
	for _, c := range h.calls {
		if c.method == method {
			out = append(out, c)
		}
	}
	return out
}

func (h *fakeHost) lastReq(method string) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := len(h.calls) - 1; i >= 0; i-- {
		if h.calls[i].method == method {
			return h.calls[i].req
		}
	}
	return nil
}

func cameraReply() []byte {
	b, _ := json.Marshal(wire.CameraView{
		Eye: types.NewPoint(10, 0, 0), Target: types.NewPoint(0, 0, 0),
		Up: types.NewVector(0, 0, 1), FOV: 0.78,
	})
	return b
}

// fakeDevice is a named test fake for device.Device backed by a buffered sample channel.
type fakeDevice struct {
	mu     sync.Mutex
	ch     chan device.MotionSample
	closed bool
}

func newFakeDevice(samples ...device.MotionSample) *fakeDevice {
	ch := make(chan device.MotionSample, len(samples))
	for _, s := range samples {
		ch <- s
	}
	close(ch)
	return &fakeDevice{ch: ch}
}

func newOpenFakeDevice() *fakeDevice {
	return &fakeDevice{ch: make(chan device.MotionSample, 4)}
}

func (d *fakeDevice) Samples() <-chan device.MotionSample { return d.ch }

func (d *fakeDevice) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	return nil
}

func (d *fakeDevice) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

// fakeDeviceOpener is a named test fake for device.Opener.
type fakeDeviceOpener struct {
	dev device.Device
	err error
}

func (o *fakeDeviceOpener) Open() (device.Device, error) {
	if o.err != nil {
		return nil, o.err
	}
	return o.dev, nil
}

func newEngine(t *testing.T) (*Engine, *fakeHost) {
	t.Helper()
	host := newFakeHost()
	opener := &fakeDeviceOpener{dev: newFakeDevice()}
	return NewEngine(host, opener.Open), host
}

func TestRegisterCommandsMultiRibbonViewNavigation(t *testing.T) {
	eng, host := newEngine(t)
	if err := eng.Setup(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	created := host.callsOf(wire.MethodCommandsCreate)
	if len(created) != 4 {
		t.Fatalf("created %d commands, want 4", len(created))
	}
	if host.countOf(wire.MethodDockableWindowsSet) != 0 {
		t.Fatal("utility add-in must register zero permanent DockableWindows")
	}

	wantRibbons := []types.RibbonKey{types.PartRibbon, types.AssemblyRibbon, types.DrawingRibbon}
	byID := make(map[string]wire.CreateCommandArgs, len(created))
	for _, c := range created {
		var a wire.CreateCommandArgs
		if err := json.Unmarshal(c.req, &a); err != nil {
			t.Fatal(err)
		}
		byID[a.ID] = a
		if a.Ribbon != types.PartRibbon || !reflect.DeepEqual(a.Ribbons, wantRibbons) {
			t.Errorf("command %q ribbons = (%q, %v), want Part + %v", a.ID, a.Ribbon, a.Ribbons, wantRibbons)
		}
		if a.Tab != "View" || a.Category != "Navigation" || a.Placement != types.PlacementRibbon {
			t.Errorf("command %q placed at tab=%q category=%q placement=%v", a.ID, a.Tab, a.Category, a.Placement)
		}
	}

	toggle := byID[ToggleCommandID]
	if toggle.Kind != types.ToggleControl || toggle.ButtonStyle != types.LargeIconButton || toggle.IconSVG == "" {
		t.Errorf("Toggle spec mismatch: kind=%v style=%v iconLen=%d", toggle.Kind, toggle.ButtonStyle, len(toggle.IconSVG))
	}

	for _, id := range []string{HomeCommandID, SensitivityCommandID, SettingsCommandID} {
		cmd, ok := byID[id]
		if !ok {
			t.Fatalf("missing command %q", id)
		}
		if cmd.Kind != types.ButtonControl || cmd.ButtonStyle != types.SmallIconButton {
			t.Errorf("command %q kind=%v style=%v, want ButtonControl + SmallIconButton", id, cmd.Kind, cmd.ButtonStyle)
		}
		if cmd.IconSVG == "" || cmd.IconSmallSVG == "" {
			t.Errorf("command %q missing 16x16 IconSVG/IconSmallSVG", id)
		}
	}
	if byID[SensitivityCommandID].DisplayName != "Sensitivity: Medium" {
		t.Errorf("initial sensitivity label = %q, want %q", byID[SensitivityCommandID].DisplayName, "Sensitivity: Medium")
	}

	var initState wire.SetCommandStateArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodCommandsSetState), &initState); err != nil {
		t.Fatal(err)
	}
	if initState.ID != ToggleCommandID || !initState.Active {
		t.Errorf("initial toggle SetState = %+v, want ID=%q Active=true", initState, ToggleCommandID)
	}
}

func TestSetupPropagatesCommandRegistrationError(t *testing.T) {
	host := newFakeHost()
	host.errs[wire.MethodCommandsCreate] = errors.New("rpc create failed")
	opener := &fakeDeviceOpener{dev: newFakeDevice()}
	eng := NewEngine(host, opener.Open)
	if err := eng.Setup(); err == nil {
		t.Fatal("expected Setup to return command creation error")
	}
}

func TestOnSampleDrivesCamera(t *testing.T) {
	eng, host := newEngine(t)
	eng.onSample(device.MotionSample{Rz: 1, Period: time.Second})

	if host.countOf(wire.MethodViewGetCamera) != 1 {
		t.Fatalf("expected one camera read, got %d", host.countOf(wire.MethodViewGetCamera))
	}
	if host.countOf(wire.MethodViewSetCamera) != 1 {
		t.Fatalf("expected one camera write, got %d", host.countOf(wire.MethodViewSetCamera))
	}
	var got wire.SetCameraArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodViewSetCamera), &got); err != nil {
		t.Fatal(err)
	}
	if got.Eye.X == 10 && got.Eye.Y == 0 {
		t.Fatalf("camera did not move: %+v", got.Eye)
	}
	if d := got.Eye.DistanceTo(got.Target); d < 9.9 || d > 10.1 {
		t.Fatalf("orbit changed distance to %v", d)
	}
}

func TestOnSampleToleratesCameraTransportErrors(t *testing.T) {
	eng, host := newEngine(t)
	host.errs[wire.MethodViewGetCamera] = errors.New("camera unavailable")
	eng.onSample(device.MotionSample{Rz: 1, Period: time.Second})
	if host.countOf(wire.MethodViewSetCamera) != 0 {
		t.Fatal("SetCamera should not run when GetCamera fails")
	}

	delete(host.errs, wire.MethodViewGetCamera)
	host.errs[wire.MethodViewSetCamera] = errors.New("set camera failed")
	eng.onSample(device.MotionSample{Rz: 1, Period: time.Second})
	if host.countOf(wire.MethodViewSetCamera) != 1 {
		t.Fatal("expected SetCamera attempt after GetCamera recovered")
	}
}

func TestDisabledAndZeroSamplesDoNotDriveCamera(t *testing.T) {
	eng, host := newEngine(t)
	eng.onSample(device.MotionSample{Period: time.Second})
	eng.dispatchCommand(ToggleCommandID)
	eng.onSample(device.MotionSample{Tx: 1, Period: time.Second})
	if host.countOf(wire.MethodViewSetCamera) != 0 {
		t.Fatal("disabled or zero sample moved the camera")
	}
}

func TestGestureCachesCameraReadUntilRest(t *testing.T) {
	eng, host := newEngine(t)
	eng.onSample(device.MotionSample{Rz: 1, Period: time.Second})
	eng.onSample(device.MotionSample{Rz: 1, Period: time.Second})
	if n := host.countOf(wire.MethodViewGetCamera); n != 1 {
		t.Fatalf("gesture read the camera %d times, want 1", n)
	}
	eng.onSample(device.MotionSample{Period: time.Second}) // rest ends gesture
	eng.onSample(device.MotionSample{Rz: 1, Period: time.Second})
	if n := host.countOf(wire.MethodViewGetCamera); n != 2 {
		t.Fatalf("expected fresh read on new gesture (2), got %d", n)
	}
}

func TestToggleEnabledAndHomeOrientation(t *testing.T) {
	eng, host := newEngine(t)
	eng.dispatchCommand(ToggleCommandID)
	var st wire.SetCommandStateArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodCommandsSetState), &st); err != nil {
		t.Fatal(err)
	}
	if st.ID != ToggleCommandID || st.Active {
		t.Fatalf("toggle state not reflected: %+v", st)
	}

	eng.dispatchCommand(HomeCommandID)
	var orient wire.SetOrientationArgs
	if err := json.Unmarshal(host.lastReq(wire.MethodViewSetOrientation), &orient); err != nil {
		t.Fatal(err)
	}
	if orient.Orientation != types.IsoTopRightViewOrientation || !orient.Fit {
		t.Fatalf("home did not request a fitted iso view: %+v", orient)
	}
}

func TestSensitivityCyclesLabelsAndSpeeds(t *testing.T) {
	eng, host := newEngine(t)
	wantSequence := []struct {
		label string
		scale float64
	}{
		{"Sensitivity: High", 2.0},
		{"Sensitivity: Low", 0.5},
		{"Sensitivity: Medium", 1.0},
	}
	baseOrbit := DefaultTuning().Config().OrbitSpeed
	for _, want := range wantSequence {
		eng.dispatchCommand(SensitivityCommandID)
		var st wire.SetCommandStateArgs
		if err := json.Unmarshal(host.lastReq(wire.MethodCommandsSetState), &st); err != nil {
			t.Fatal(err)
		}
		if st.ID != SensitivityCommandID || st.DisplayName != want.label {
			t.Fatalf("SetState = %+v, want label %q", st, want.label)
		}
		if got := eng.Config().OrbitSpeed; got != baseOrbit*want.scale {
			t.Fatalf("OrbitSpeed = %v, want %v", got, baseOrbit*want.scale)
		}
	}
}

func TestNotifyRoutesCommandStartedAndIgnoresNoise(t *testing.T) {
	eng, _ := newEngine(t)
	ev, _ := json.Marshal(wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: ToggleCommandID})
	eng.Notify(ev)
	if eng.enabled {
		t.Fatal("Notify did not dispatch ToggleCommandID")
	}
	eng.Notify([]byte(`{"type":"command.started","command":"Other.Command"}`))
	eng.Notify([]byte(`{"type":"something.else"}`))
	eng.Notify([]byte(`not json`))
}

func TestRunLoopDrainsAndStopCancelsActiveStream(t *testing.T) {
	host := newFakeHost()
	drainedDev := newFakeDevice(device.MotionSample{Rz: 1, Period: time.Second})
	opener := &fakeDeviceOpener{dev: drainedDev}
	eng := NewEngine(host, opener.Open)
	if err := eng.Setup(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	waitFor(t, func() bool { return host.countOf(wire.MethodViewSetCamera) >= 1 })
	eng.Stop()
	if !drainedDev.isClosed() {
		t.Fatal("Stop did not close drained device")
	}
	eng.Stop() // idempotent

	// Also verify Stop exits via done channel when the device stream remains open.
	liveDev := newOpenFakeDevice()
	liveOpener := &fakeDeviceOpener{dev: liveDev}
	liveEng := NewEngine(host, liveOpener.Open)
	if err := liveEng.Setup(); err != nil {
		t.Fatalf("live Setup: %v", err)
	}
	liveEng.Stop()
	if !liveDev.isClosed() {
		t.Fatal("Stop did not close live open device")
	}
}

func TestStartDeviceToleratesOpenError(t *testing.T) {
	host := newFakeHost()
	opener := &fakeDeviceOpener{err: errors.New("no device")}
	eng := NewEngine(host, opener.Open)
	if err := eng.Setup(); err != nil {
		t.Fatalf("Setup should tolerate missing device: %v", err)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition not met before deadline")
}

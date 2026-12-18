package audio

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"

	"github.com/gen2brain/malgo"

	"github.com/h4rv9y/mic-link/internal/protocol"
)

// MalgoEngine implements Engine using miniaudio via malgo (CoreAudio on macOS, WASAPI Shared on Windows).
type MalgoEngine struct {
	mu      sync.Mutex
	ctx     *malgo.AllocatedContext
	initErr error
	closed  bool
}

// NewMalgoEngine initializes the underlying miniaudio context.
func NewMalgoEngine() *MalgoEngine {
	e := &MalgoEngine{}
	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		e.initErr = err
		return e
	}
	e.ctx = ctx
	return e
}

func (e *MalgoEngine) ensureContextLocked() (*malgo.AllocatedContext, error) {
	if e.closed {
		return nil, errors.New("audio engine closed")
	}
	if e.ctx != nil {
		return e.ctx, nil
	}
	ctx, err := malgo.InitContext(nil, malgo.ContextConfig{}, nil)
	if err != nil {
		e.initErr = err
		return nil, err
	}
	e.ctx = ctx
	e.initErr = nil
	return e.ctx, nil
}

// Close releases the miniaudio context.
func (e *MalgoEngine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	if e.ctx != nil {
		err := e.ctx.Uninit()
		e.ctx.Free()
		e.ctx = nil
		return err
	}
	return nil
}

// ListCaptureDevices enumerates all active capture devices.
func (e *MalgoEngine) ListCaptureDevices() ([]DeviceInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ctx, err := e.ensureContextLocked()
	if err != nil {
		return nil, err
	}
	return e.listDevicesLocked(ctx, malgo.Capture)
}

// ListPlaybackDevices enumerates all active playback devices.
func (e *MalgoEngine) ListPlaybackDevices() ([]DeviceInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ctx, err := e.ensureContextLocked()
	if err != nil {
		return nil, err
	}
	return e.listDevicesLocked(ctx, malgo.Playback)
}

func (e *MalgoEngine) listDevicesLocked(ctx *malgo.AllocatedContext, kind malgo.DeviceType) ([]DeviceInfo, error) {
	infos, err := ctx.Devices(kind)
	if err != nil {
		return nil, err
	}
	out := make([]DeviceInfo, 0, len(infos))
	for _, info := range infos {
		name := strings.TrimSpace(info.Name())
		if name == "" {
			continue
		}
		dk := DeviceKindCapture
		isVirt := IsAnyVirtualAudioName(name)
		if kind == malgo.Playback {
			dk = DeviceKindPlayback
		}
		out = append(out, DeviceInfo{
			ID:        info.ID.String(),
			Name:      name,
			Kind:      dk,
			IsDefault: info.IsDefault != 0,
			IsVirtual: isVirt,
		})
	}
	return out, nil
}

// Diagnose inspects physical microphones, virtual loopback drivers (including a 48kHz open check),
// and OS microphone permissions.
func (e *MalgoEngine) Diagnose() Diagnostics {
	permState, permDetail := CheckMicrophonePermission()
	diag := Diagnostics{
		VirtualDriverStatus: DriverNotInstalled,
		VirtualDriverName:   DefaultVirtualDriverName(),
		VirtualInputName:    DefaultVirtualInputName(),
		VirtualInstallURL:   VirtualDriverInstallURL(),
		PermissionState:     permState,
		PermissionDetail:    permDetail,
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	ctx, err := e.ensureContextLocked()
	if err != nil {
		diag.AudioInitError = err.Error()
		diag.VirtualDriverStatus = DriverPermissionError
		diag.VirtualDriverDetail = "音频引擎初始化失败：" + err.Error()
		return diag
	}

	captures, capErr := ctx.Devices(malgo.Capture)
	playbacks, playErr := ctx.Devices(malgo.Playback)
	if capErr != nil || playErr != nil {
		diag.VirtualDriverStatus = DriverPermissionError
		if capErr != nil {
			diag.AudioInitError = capErr.Error()
		} else {
			diag.AudioInitError = playErr.Error()
		}
		diag.VirtualDriverDetail = "枚举音频设备失败：" + diag.AudioInitError
		return diag
	}

	var virtualCaptures []malgo.DeviceInfo
	for _, info := range captures {
		name := strings.TrimSpace(info.Name())
		if name == "" {
			continue
		}
		dev := DeviceInfo{
			ID:        info.ID.String(),
			Name:      name,
			Kind:      DeviceKindCapture,
			IsDefault: info.IsDefault != 0,
			IsVirtual: IsAnyVirtualAudioName(name),
		}
		diag.AllCaptureDevices = append(diag.AllCaptureDevices, dev)
		if !dev.IsVirtual {
			diag.PhysicalMics = append(diag.PhysicalMics, dev)
		}
		if IsVirtualCaptureName(name) {
			virtualCaptures = append(virtualCaptures, info)
		}
	}

	var virtualPlaybacks []malgo.DeviceInfo
	for _, info := range playbacks {
		name := strings.TrimSpace(info.Name())
		if name == "" {
			continue
		}
		dev := DeviceInfo{
			ID:        info.ID.String(),
			Name:      name,
			Kind:      DeviceKindPlayback,
			IsDefault: info.IsDefault != 0,
			IsVirtual: IsAnyVirtualAudioName(name),
		}
		diag.PlaybackDevices = append(diag.PlaybackDevices, dev)
		if IsVirtualPlaybackName(name) {
			virtualPlaybacks = append(virtualPlaybacks, info)
			diag.VirtualOutputs = append(diag.VirtualOutputs, dev)
		}
	}

	// Evaluate virtual driver health according to DESIGN.md section 8.
	switch {
	case len(virtualPlaybacks) == 0 && len(virtualCaptures) == 0:
		diag.VirtualDriverStatus = DriverNotInstalled
		diag.VirtualDriverDetail = fmt.Sprintf("未检测到 %s，请先安装虚拟声卡或改用扬声器试听", diag.VirtualDriverName)
	case len(virtualPlaybacks) == 0 || len(virtualCaptures) == 0:
		diag.VirtualDriverStatus = DriverPartialLoopback
		if len(virtualPlaybacks) > 0 {
			diag.VirtualDriverName = strings.TrimSpace(virtualPlaybacks[0].Name())
		}
		diag.VirtualDriverDetail = fmt.Sprintf("仅检测到部分 %s 输入/输出回路，请检查系统声音设置或重新安装驱动", diag.VirtualDriverName)
	default:
		chosenPlay := chooseBestVirtual(virtualPlaybacks)
		chosenCap := chooseBestVirtual(virtualCaptures)
		diag.VirtualDriverName = strings.TrimSpace(chosenPlay.Name())
		diag.VirtualInputName = strings.TrimSpace(chosenCap.Name())

		// Verify 48 kHz playback open works on the virtual output.
		if err := probePlayback48kLocked(ctx, chosenPlay.ID); err != nil {
			diag.VirtualDriverStatus = DriverOpenFailed
			diag.VirtualDriverDetail = fmt.Sprintf("检测到 %s，但 48 kHz 输出无法打开：%v", diag.VirtualDriverName, err)
		} else {
			diag.VirtualDriverStatus = DriverReady
			diag.VirtualDriverDetail = fmt.Sprintf("%s 输出可用 · 48 kHz", diag.VirtualDriverName)
		}
	}

	return diag
}

func chooseBestVirtual(devices []malgo.DeviceInfo) malgo.DeviceInfo {
	// Prefer "2ch" BlackHole on macOS or "CABLE Input"/"CABLE Output" on Windows.
	for _, d := range devices {
		lower := strings.ToLower(d.Name())
		if runtime.GOOS == "darwin" && strings.Contains(lower, "2ch") {
			return d
		}
		if runtime.GOOS == "windows" && (strings.Contains(lower, "cable input") || strings.Contains(lower, "cable output")) {
			return d
		}
	}
	return devices[0]
}

func probePlayback48kLocked(ctx *malgo.AllocatedContext, id malgo.DeviceID) error {
	deviceID := id
	cfg := malgo.DefaultDeviceConfig(malgo.Playback)
	cfg.Playback.Format = malgo.FormatF32
	cfg.Playback.Channels = Channels
	cfg.Playback.ShareMode = malgo.Shared
	cfg.Playback.DeviceID = deviceID.Pointer()
	cfg.SampleRate = SampleRate
	cfg.PeriodSizeInMilliseconds = FrameDurationMs

	dev, err := malgo.InitDevice(ctx.Context, cfg, malgo.DeviceCallbacks{
		Data: func(pOutput, pInput []byte, framecount uint32) {},
	})
	if err != nil {
		return err
	}
	dev.Uninit()
	return nil
}

type malgoCaptureStream struct {
	name      string
	device    *malgo.Device
	frameCh   chan [FrameSamples]float32
	doneCh    chan struct{}
	closeOnce sync.Once
}

func (s *malgoCaptureStream) DeviceName() string { return s.name }

func (s *malgoCaptureStream) Close() error {
	var retErr error
	s.closeOnce.Do(func() {
		if s.device != nil {
			if err := s.device.Stop(); err != nil {
				retErr = err
			}
			s.device.Uninit()
		}
		close(s.doneCh)
	})
	return retErr
}

// StartCapture opens the selected (or default physical) microphone in shared mode at 48kHz mono,
// processes gain/mute in float32, updates meter, and invokes onFrame with 960-byte 10ms PCM16LE frames.
func (e *MalgoEngine) StartCapture(deviceName string, route *AudioRoute, meter *LevelMeter, onFrame func(pcm16 []byte)) (CaptureStream, error) {
	e.mu.Lock()
	ctx, err := e.ensureContextLocked()
	if err != nil {
		e.mu.Unlock()
		return nil, err
	}

	captures, err := ctx.Devices(malgo.Capture)
	if err != nil {
		e.mu.Unlock()
		return nil, fmt.Errorf("枚举麦克风失败: %w", err)
	}
	if len(captures) == 0 {
		e.mu.Unlock()
		return nil, errors.New("未检测到可用的麦克风设备")
	}

	var chosen *malgo.DeviceInfo
	wanted := strings.TrimSpace(deviceName)
	if wanted != "" {
		for i := range captures {
			if strings.TrimSpace(captures[i].Name()) == wanted {
				chosen = &captures[i]
				break
			}
		}
	}
	if chosen == nil {
		// Prefer default non-virtual capture device, then any non-virtual, then default.
		for i := range captures {
			if captures[i].IsDefault != 0 && !IsAnyVirtualAudioName(captures[i].Name()) {
				chosen = &captures[i]
				break
			}
		}
	}
	if chosen == nil {
		for i := range captures {
			if !IsAnyVirtualAudioName(captures[i].Name()) {
				chosen = &captures[i]
				break
			}
		}
	}
	if chosen == nil {
		chosen = &captures[0]
	}

	resolvedName := strings.TrimSpace(chosen.Name())
	deviceID := chosen.ID

	// Detect whether this capture device is natively 2-channel stereo (e.g., Steinberg UR22C,
	// Focusrite Scarlett, etc.). Capturing stereo and applying smart mono mix avoids the -6 dB
	// drop caused by blind (L+R)/2 averaging when a single XLR mic is plugged into Input 1 or 2.
	captureChannels := uint32(Channels)
	if info, infoErr := ctx.DeviceInfo(malgo.Capture, deviceID, malgo.Shared); infoErr == nil {
		hasMono := false
		hasStereo := false
		for _, f := range info.Formats {
			if f.Channels == 1 {
				hasMono = true
			} else if f.Channels == 2 {
				hasStereo = true
			}
		}
		if hasStereo && !hasMono {
			captureChannels = 2
		}
	}

	makeCaptureCfg := func(ch uint32) malgo.DeviceConfig {
		c := malgo.DefaultDeviceConfig(malgo.Capture)
		c.Capture.Format = malgo.FormatF32
		c.Capture.Channels = ch
		c.Capture.ShareMode = malgo.Shared // Explicit WASAPI Shared mode; never Exclusive.
		c.Capture.DeviceID = deviceID.Pointer()
		c.SampleRate = SampleRate
		c.PeriodSizeInMilliseconds = FrameDurationMs
		c.Alsa.NoMMap = 1
		return c
	}

	stream := &malgoCaptureStream{
		name:    resolvedName,
		frameCh: make(chan [FrameSamples]float32, 32),
		doneCh:  make(chan struct{}),
	}

	// Buffers owned exclusively by the real-time audio callback thread (zero blocking, zero logging).
	var acc [FrameSamples]float32
	accLen := 0
	tmp := make([]float32, 2048)
	rawStereo := make([]float32, 4096)
	var leftEnv, rightEnv float64
	curWL, curWR := float32(0.5), float32(0.5)

	initWithChannels := func(ch uint32) (*malgo.Device, error) {
		activeCh := int(ch)
		return malgo.InitDevice(ctx.Context, makeCaptureCfg(ch), malgo.DeviceCallbacks{
			Data: func(pOutput, pInput []byte, framecount uint32) {
				n := int(framecount)
				if n <= 0 || len(pInput) < n*activeCh*4 {
					return
				}
				if cap(tmp) < n {
					tmp = make([]float32, n)
				}
				samples := tmp[:n]
				if activeCh == 2 {
					needFloats := n * 2
					if cap(rawStereo) < needFloats {
						rawStereo = make([]float32, needFloats)
					}
					interleaved := rawStereo[:needFloats]
					BytesToFloat32LE(interleaved, pInput[:needFloats*4])
					curWL, curWR, leftEnv, rightEnv = smartStereoToMono(samples, interleaved, curWL, curWR, leftEnv, rightEnv)
				} else {
					BytesToFloat32LE(samples, pInput[:n*4])
				}

				offset := 0
				for offset < n {
					need := FrameSamples - accLen
					take := n - offset
					if take > need {
						take = need
					}
					copy(acc[accLen:accLen+take], samples[offset:offset+take])
					accLen += take
					offset += take
					if accLen == FrameSamples {
						frame := acc
						accLen = 0
						select {
						case stream.frameCh <- frame:
						default:
							// Drop oldest frame if consumer fell behind so callback never blocks.
							select {
							case <-stream.frameCh:
							default:
							}
							select {
							case stream.frameCh <- frame:
							default:
							}
						}
					}
				}
			},
		})
	}

	dev, err := initWithChannels(captureChannels)
	if err != nil && captureChannels == 2 {
		// Fall back cleanly to mono if 2-channel open is rejected by the driver.
		dev, err = initWithChannels(Channels)
	}
	e.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("无法打开麦克风 %q: %w", resolvedName, err)
	}

	stream.device = dev

	// Start processing/sending pump goroutine before starting audio callbacks.
	go func() {
		pcmBuf := make([]byte, FrameBytesPCM16)
		for {
			select {
			case <-stream.doneCh:
				return
			case frame := <-stream.frameCh:
				if route != nil {
					route.Process(frame[:])
				}
				if meter != nil {
					if route != nil && route.Muted() {
						meter.PushSilence()
					} else {
						meter.Push(frame[:])
					}
				}
				Float32ToPCM16LE(pcmBuf, frame[:])
				if onFrame != nil {
					onFrame(pcmBuf)
				}
			}
		}
	}()

	if err := dev.Start(); err != nil {
		_ = stream.Close()
		return nil, fmt.Errorf("无法启动麦克风采集 %q: %w", resolvedName, err)
	}

	return stream, nil
}

type malgoPlaybackStream struct {
	name      string
	detail    string
	device    *malgo.Device
	closeOnce sync.Once
}

func (s *malgoPlaybackStream) DeviceName() string   { return s.name }
func (s *malgoPlaybackStream) DeviceDetail() string { return s.detail }

func (s *malgoPlaybackStream) Close() error {
	var retErr error
	s.closeOnce.Do(func() {
		if s.device != nil {
			if err := s.device.Stop(); err != nil {
				retErr = err
			}
			s.device.Uninit()
		}
	})
	return retErr
}

// StartPlayback opens either the virtual loopback output (BlackHole / VB-CABLE) or a physical speaker
// in shared mode at 48kHz and pulls audio frames from jitter through route into the hardware callback.
func (e *MalgoEngine) StartPlayback(receiveMode string, preferredDeviceName string, jitter *JitterBuffer, route *AudioRoute, meter *LevelMeter) (PlaybackStream, error) {
	e.mu.Lock()
	ctx, err := e.ensureContextLocked()
	if err != nil {
		e.mu.Unlock()
		return nil, err
	}

	playbacks, err := ctx.Devices(malgo.Playback)
	if err != nil {
		e.mu.Unlock()
		return nil, fmt.Errorf("枚举输出设备失败: %w", err)
	}
	if len(playbacks) == 0 {
		e.mu.Unlock()
		return nil, errors.New("未检测到可用的音频输出设备")
	}

	var chosen *malgo.DeviceInfo
	resolvedName := ""
	resolvedDetail := ""

	if receiveMode == protocol.ReceiveModeVirtual {
		var virtuals []malgo.DeviceInfo
		for _, p := range playbacks {
			if IsVirtualPlaybackName(p.Name()) {
				virtuals = append(virtuals, p)
			}
		}
		if len(virtuals) == 0 {
			e.mu.Unlock()
			return nil, fmt.Errorf("未检测到虚拟声卡 %s，请先安装或切换到扬声器试听", DefaultVirtualDriverName())
		}
		best := chooseBestVirtual(virtuals)
		if preferred := strings.TrimSpace(preferredDeviceName); preferred != "" {
			for _, v := range virtuals {
				if strings.TrimSpace(v.Name()) == preferred {
					best = v
					break
				}
			}
		}
		chosen = &best
		resolvedName = strings.TrimSpace(best.Name())
		if runtime.GOOS == "windows" {
			resolvedDetail = "CABLE Output · 48 kHz"
		} else {
			resolvedDetail = resolvedName + " · 48 kHz"
		}
	} else {
		// Speakers mode: pick preferred non-virtual device, else default non-virtual, else system default.
		if preferred := strings.TrimSpace(preferredDeviceName); preferred != "" {
			for i := range playbacks {
				if strings.TrimSpace(playbacks[i].Name()) == preferred && !IsAnyVirtualAudioName(playbacks[i].Name()) {
					chosen = &playbacks[i]
					break
				}
			}
		}
		if chosen == nil {
			for i := range playbacks {
				if playbacks[i].IsDefault != 0 && !IsAnyVirtualAudioName(playbacks[i].Name()) {
					chosen = &playbacks[i]
					break
				}
			}
		}
		if chosen == nil {
			for i := range playbacks {
				if !IsAnyVirtualAudioName(playbacks[i].Name()) {
					chosen = &playbacks[i]
					break
				}
			}
		}
		if chosen == nil {
			chosen = &playbacks[0]
		}
		resolvedName = strings.TrimSpace(chosen.Name())
		resolvedDetail = "本机扬声器试听 · 48 kHz"
	}

	deviceID := chosen.ID
	cfg := malgo.DefaultDeviceConfig(malgo.Playback)
	cfg.Playback.Format = malgo.FormatF32
	cfg.Playback.Channels = Channels
	cfg.Playback.ShareMode = malgo.Shared
	cfg.Playback.DeviceID = deviceID.Pointer()
	cfg.SampleRate = SampleRate
	cfg.PeriodSizeInMilliseconds = FrameDurationMs
	cfg.Alsa.NoMMap = 1

	adapter := NewPlaybackAdapter(jitter)
	tmp := make([]float32, 2048)

	dev, err := malgo.InitDevice(ctx.Context, cfg, malgo.DeviceCallbacks{
		Data: func(pOutput, pInput []byte, framecount uint32) {
			n := int(framecount)
			if n <= 0 || len(pOutput) < n*4 {
				return
			}
			if cap(tmp) < n {
				tmp = make([]float32, n)
			}
			samples := tmp[:n]
			gotAudio := adapter.Read(samples)
			if route != nil {
				route.Process(samples)
			}
			if meter != nil {
				if gotAudio && (route == nil || !route.Muted()) {
					meter.Push(samples)
				} else {
					meter.PushSilence()
				}
			}
			Float32LEToBytes(pOutput[:n*4], samples)
		},
	})
	e.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("无法打开输出设备 %q: %w", resolvedName, err)
	}

	stream := &malgoPlaybackStream{
		name:   resolvedName,
		detail: resolvedDetail,
		device: dev,
	}
	if err := dev.Start(); err != nil {
		_ = stream.Close()
		return nil, fmt.Errorf("无法启动音频输出 %q: %w", resolvedName, err)
	}
	return stream, nil
}

// smartStereoToMono mixes interleaved stereo float32 frames into mono without
// losing 6 dB when a single microphone is connected to only Left or Right of a
// 2-channel audio interface (e.g., Steinberg UR22C, Focusrite Scarlett).
func smartStereoToMono(dst, interleaved []float32, curWL, curWR float32, leftEnv, rightEnv float64) (float32, float32, float64, float64) {
	n := len(dst)
	if n == 0 || len(interleaved) < n*2 {
		return curWL, curWR, leftEnv, rightEnv
	}

	var sumL, sumR float64
	for i := 0; i < n; i++ {
		l := float64(interleaved[i*2])
		r := float64(interleaved[i*2+1])
		sumL += l * l
		sumR += r * r
	}
	rmsL := math.Sqrt(sumL / float64(n))
	rmsR := math.Sqrt(sumR / float64(n))

	leftEnv = leftEnv*0.85 + rmsL*0.15
	rightEnv = rightEnv*0.85 + rmsR*0.15

	targetWL, targetWR := float32(0.5), float32(0.5)
	const activeThresh = 0.0005 // ~ -66 dBFS
	if leftEnv > activeThresh && leftEnv > rightEnv*6.0 {
		targetWL, targetWR = 1.0, 0.0
	} else if rightEnv > activeThresh && rightEnv > leftEnv*6.0 {
		targetWL, targetWR = 0.0, 1.0
	}

	invN := float32(1.0) / float32(n)
	stepL := (targetWL - curWL) * invN
	stepR := (targetWR - curWR) * invN
	wL, wR := curWL, curWR
	for i := 0; i < n; i++ {
		dst[i] = interleaved[i*2]*wL + interleaved[i*2+1]*wR
		wL += stepL
		wR += stepR
	}
	return targetWL, targetWR, leftEnv, rightEnv
}

//go:build darwin

package audio

/*
#cgo LDFLAGS: -framework CoreAudio -framework CoreFoundation
#include <CoreAudio/CoreAudio.h>
#include <CoreFoundation/CoreFoundation.h>
#include <math.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <string.h>

#define MICLINK_CA_PLAY_RING_SIZE 32768u
#define MICLINK_CA_PLAY_RING_MASK (MICLINK_CA_PLAY_RING_SIZE - 1u)

// Capture ring stores float32 samples (interleaved L,R for 2ch or mono for 1ch).
// Power of two divisible by 2 so frame boundaries never split across wraparound.
#define MICLINK_CA_CAP_RING_SIZE 65536u
#define MICLINK_CA_CAP_RING_MASK (MICLINK_CA_CAP_RING_SIZE - 1u)

typedef struct {
    AudioDeviceID id;
    char name[256];
    char uid[256];
    int inputChannels;
    int outputChannels;
    int isDefaultInput;
    int isDefaultOutput;
    double inputSampleRate;
    double outputSampleRate;
} miclink_ca_device_info;

static void miclink_ca_trim(char* s) {
    if (!s) return;
    size_t len = strlen(s);
    while (len > 0 && (s[len - 1] == ' ' || s[len - 1] == '\t' || s[len - 1] == '\r' || s[len - 1] == '\n')) {
        s[--len] = '\0';
    }
    size_t start = 0;
    while (s[start] == ' ' || s[start] == '\t' || s[start] == '\r' || s[start] == '\n') {
        start++;
    }
    if (start > 0) {
        memmove(s, s + start, len - start + 1);
    }
}

static int miclink_ca_channel_count(AudioDeviceID devID, AudioObjectPropertyScope scope) {
    AudioObjectPropertyAddress addr = {
        kAudioDevicePropertyStreamConfiguration,
        scope,
        kAudioObjectPropertyElementMain
    };
    UInt32 size = 0;
    if (AudioObjectGetPropertyDataSize(devID, &addr, 0, NULL, &size) != noErr || size == 0) {
        return 0;
    }
    AudioBufferList* list = (AudioBufferList*)malloc(size);
    if (!list) {
        return 0;
    }
    int channels = 0;
    if (AudioObjectGetPropertyData(devID, &addr, 0, NULL, &size, list) == noErr) {
        for (UInt32 i = 0; i < list->mNumberBuffers; i++) {
            channels += (int)list->mBuffers[i].mNumberChannels;
        }
    }
    free(list);
    return channels;
}

static double miclink_ca_sample_rate(AudioDeviceID devID, AudioObjectPropertyScope scope) {
    AudioObjectPropertyAddress addr = {
        kAudioDevicePropertyNominalSampleRate,
        scope,
        kAudioObjectPropertyElementMain
    };
    Float64 sr = 0.0;
    UInt32 size = (UInt32)sizeof(sr);
    if (AudioObjectGetPropertyData(devID, &addr, 0, NULL, &size, &sr) != noErr) {
        return 0.0;
    }
    return (double)sr;
}

static void miclink_ca_copy_cfstring_prop(AudioDeviceID devID, AudioObjectPropertySelector sel, char* dst, size_t dstLen) {
    dst[0] = '\0';
    AudioObjectPropertyAddress addr = {
        sel,
        kAudioObjectPropertyScopeGlobal,
        kAudioObjectPropertyElementMain
    };
    CFStringRef str = NULL;
    UInt32 size = (UInt32)sizeof(str);
    if (AudioObjectGetPropertyData(devID, &addr, 0, NULL, &size, &str) == noErr && str) {
        (void)CFStringGetCString(str, dst, (CFIndex)dstLen, kCFStringEncodingUTF8);
        CFRelease(str);
        miclink_ca_trim(dst);
    }
}

static AudioDeviceID miclink_ca_default_device(AudioObjectPropertySelector sel) {
    AudioObjectPropertyAddress addr = {
        sel,
        kAudioObjectPropertyScopeGlobal,
        kAudioObjectPropertyElementMain
    };
    AudioDeviceID devID = kAudioObjectUnknown;
    UInt32 size = (UInt32)sizeof(devID);
    if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &addr, 0, NULL, &size, &devID) != noErr) {
        return kAudioObjectUnknown;
    }
    return devID;
}

static int miclink_ca_list_devices(miclink_ca_device_info** outList, int* outCount) {
    if (!outList || !outCount) return -1;
    *outList = NULL;
    *outCount = 0;

    AudioObjectPropertyAddress addr = {
        kAudioHardwarePropertyDevices,
        kAudioObjectPropertyScopeGlobal,
        kAudioObjectPropertyElementMain
    };
    UInt32 size = 0;
    OSStatus st = AudioObjectGetPropertyDataSize(kAudioObjectSystemObject, &addr, 0, NULL, &size);
    if (st != noErr) {
        return (int)st;
    }
    if (size == 0) {
        return 0;
    }

    UInt32 count = size / (UInt32)sizeof(AudioDeviceID);
    AudioDeviceID* ids = (AudioDeviceID*)malloc(size);
    if (!ids) {
        return -2;
    }
    st = AudioObjectGetPropertyData(kAudioObjectSystemObject, &addr, 0, NULL, &size, ids);
    if (st != noErr) {
        free(ids);
        return (int)st;
    }

    AudioDeviceID defIn = miclink_ca_default_device(kAudioHardwarePropertyDefaultInputDevice);
    AudioDeviceID defOut = miclink_ca_default_device(kAudioHardwarePropertyDefaultOutputDevice);

    miclink_ca_device_info* list = (miclink_ca_device_info*)calloc(count, sizeof(miclink_ca_device_info));
    if (!list) {
        free(ids);
        return -3;
    }

    for (UInt32 i = 0; i < count; i++) {
        AudioDeviceID id = ids[i];
        list[i].id = id;
        miclink_ca_copy_cfstring_prop(id, kAudioObjectPropertyName, list[i].name, sizeof(list[i].name));
        miclink_ca_copy_cfstring_prop(id, kAudioDevicePropertyDeviceUID, list[i].uid, sizeof(list[i].uid));
        list[i].inputChannels = miclink_ca_channel_count(id, kAudioDevicePropertyScopeInput);
        list[i].outputChannels = miclink_ca_channel_count(id, kAudioDevicePropertyScopeOutput);
        list[i].isDefaultInput = (id == defIn) ? 1 : 0;
        list[i].isDefaultOutput = (id == defOut) ? 1 : 0;
        if (list[i].inputChannels > 0) {
            list[i].inputSampleRate = miclink_ca_sample_rate(id, kAudioDevicePropertyScopeInput);
        }
        if (list[i].outputChannels > 0) {
            list[i].outputSampleRate = miclink_ca_sample_rate(id, kAudioDevicePropertyScopeOutput);
        }
    }

    free(ids);
    *outList = list;
    *outCount = (int)count;
    return 0;
}

static int miclink_ca_verify_float32_format(AudioDeviceID devID, AudioObjectPropertyScope scope) {
    AudioObjectPropertyAddress fmtAddr = {
        kAudioDevicePropertyStreamFormat,
        scope,
        kAudioObjectPropertyElementMain
    };
    AudioStreamBasicDescription asbd;
    memset(&asbd, 0, sizeof(asbd));
    UInt32 fmtSize = (UInt32)sizeof(asbd);
    if (AudioObjectGetPropertyData(devID, &fmtAddr, 0, NULL, &fmtSize, &asbd) != noErr) {
        return -1;
    }
    if (asbd.mFormatID != kAudioFormatLinearPCM ||
        (asbd.mFormatFlags & kAudioFormatFlagIsFloat) == 0 ||
        asbd.mBitsPerChannel != 32) {
        return -2;
    }
    return 0;
}

// Probe virtual output device readiness at 48 kHz without mutating buffer size or starting IO.
static int miclink_ca_probe_output_48k(AudioDeviceID devID) {
    if (miclink_ca_channel_count(devID, kAudioDevicePropertyScopeOutput) <= 0) {
        return -1;
    }
    if (miclink_ca_verify_float32_format(devID, kAudioDevicePropertyScopeOutput) != 0) {
        return -2;
    }
    double sr = miclink_ca_sample_rate(devID, kAudioDevicePropertyScopeOutput);
    if (fabs(sr - 48000.0) <= 1.0) {
        return 0;
    }
    AudioObjectPropertyAddress rangesAddr = {
        kAudioDevicePropertyAvailableNominalSampleRates,
        kAudioDevicePropertyScopeOutput,
        kAudioObjectPropertyElementMain
    };
    UInt32 size = 0;
    if (AudioObjectGetPropertyDataSize(devID, &rangesAddr, 0, NULL, &size) != noErr || size == 0) {
        return -3;
    }
    UInt32 count = size / (UInt32)sizeof(AudioValueRange);
    AudioValueRange* ranges = (AudioValueRange*)malloc(size);
    if (!ranges) {
        return -4;
    }
    int ok = 0;
    if (AudioObjectGetPropertyData(devID, &rangesAddr, 0, NULL, &size, ranges) == noErr) {
        for (UInt32 i = 0; i < count; i++) {
            if (ranges[i].mMinimum <= 48000.0 && 48000.0 <= ranges[i].mMaximum) {
                ok = 1;
                break;
            }
        }
    }
    free(ranges);
    return ok ? 0 : -5;
}

static double miclink_ca_prepare_sample_rate(AudioDeviceID devID, AudioObjectPropertyScope scope, double preferredSR, int trySet) {
    double sr = miclink_ca_sample_rate(devID, scope);
    if (trySet && preferredSR > 0 && fabs(sr - preferredSR) > 1.0) {
        AudioObjectPropertyAddress srAddr = {
            kAudioDevicePropertyNominalSampleRate,
            scope,
            kAudioObjectPropertyElementMain
        };
        Boolean settable = false;
        if (AudioObjectIsPropertySettable(devID, &srAddr, &settable) == noErr && settable) {
            Float64 desired = preferredSR;
            (void)AudioObjectSetPropertyData(devID, &srAddr, 0, NULL, (UInt32)sizeof(desired), &desired);
            double updated = miclink_ca_sample_rate(devID, scope);
            if (updated > 0) {
                sr = updated;
            }
        }
    }
    return sr;
}

// ============================================================================
// Direct CoreAudio HAL Playback (Lock-free C SPSC ring buffer, zero CGO in RT)
// ============================================================================

typedef struct {
    AudioDeviceID devID;
    AudioDeviceIOProcID procID;
    double deviceSR;
    float* ring;
    _Atomic uint32_t readIdx;
    _Atomic uint32_t writeIdx;
    _Atomic uint32_t lastFrameCount;
    _Atomic int running;
} miclink_ca_player;

static OSStatus miclink_ca_play_ioproc(
    AudioObjectID inDevice,
    const AudioTimeStamp* inNow,
    const AudioBufferList* inInputData,
    const AudioTimeStamp* inInputTime,
    AudioBufferList* outOutputData,
    const AudioTimeStamp* inOutputTime,
    void* inClientData
) {
    (void)inDevice;
    (void)inNow;
    (void)inInputData;
    (void)inInputTime;
    (void)inOutputTime;

    miclink_ca_player* p = (miclink_ca_player*)inClientData;
    if (!p || !outOutputData || outOutputData->mNumberBuffers == 0) {
        return noErr;
    }

    if (!atomic_load_explicit(&p->running, memory_order_relaxed)) {
        for (UInt32 b = 0; b < outOutputData->mNumberBuffers; b++) {
            if (outOutputData->mBuffers[b].mData && outOutputData->mBuffers[b].mDataByteSize > 0) {
                memset(outOutputData->mBuffers[b].mData, 0, outOutputData->mBuffers[b].mDataByteSize);
            }
        }
        return noErr;
    }

    uint32_t r0 = atomic_load_explicit(&p->readIdx, memory_order_relaxed);
    uint32_t w = atomic_load_explicit(&p->writeIdx, memory_order_acquire);
    uint32_t avail = w - r0;
    uint32_t maxConsumed = 0;
    uint32_t maxFrames = 0;

    for (UInt32 b = 0; b < outOutputData->mNumberBuffers; b++) {
        AudioBuffer* buf = &outOutputData->mBuffers[b];
        if (!buf->mData || buf->mNumberChannels == 0) {
            continue;
        }
        float* out = (float*)buf->mData;
        UInt32 ch = buf->mNumberChannels;
        UInt32 frames = (buf->mDataByteSize / (UInt32)sizeof(float)) / ch;
        if (frames > maxFrames) {
            maxFrames = frames;
        }
        uint32_t consumed = frames < avail ? frames : avail;
        if (consumed > maxConsumed) {
            maxConsumed = consumed;
        }
        for (UInt32 i = 0; i < frames; i++) {
            float s = (i < avail) ? p->ring[(r0 + i) & MICLINK_CA_PLAY_RING_MASK] : 0.0f;
            UInt32 base = i * ch;
            for (UInt32 c = 0; c < ch; c++) {
                out[base + c] = s;
            }
        }
    }

    if (maxFrames > 0) {
        atomic_store_explicit(&p->lastFrameCount, maxFrames, memory_order_relaxed);
    }
    if (maxConsumed > 0) {
        atomic_store_explicit(&p->readIdx, r0 + maxConsumed, memory_order_release);
    }
    return noErr;
}

static miclink_ca_player* miclink_ca_play_start(AudioDeviceID devID, double preferredSR, int trySetSR, int* outErr) {
    if (outErr) *outErr = 0;
    if (miclink_ca_verify_float32_format(devID, kAudioDevicePropertyScopeOutput) != 0) {
        if (outErr) *outErr = -10;
        return NULL;
    }
    double sr = miclink_ca_prepare_sample_rate(devID, kAudioDevicePropertyScopeOutput, preferredSR, trySetSR);
    if (sr <= 0.0) {
        if (outErr) *outErr = -11;
        return NULL;
    }

    miclink_ca_player* p = (miclink_ca_player*)calloc(1, sizeof(miclink_ca_player));
    if (!p) {
        if (outErr) *outErr = -12;
        return NULL;
    }
    p->ring = (float*)calloc(MICLINK_CA_PLAY_RING_SIZE, sizeof(float));
    if (!p->ring) {
        free(p);
        if (outErr) *outErr = -13;
        return NULL;
    }
    p->devID = devID;
    p->deviceSR = sr;
    atomic_store_explicit(&p->readIdx, 0, memory_order_relaxed);
    atomic_store_explicit(&p->writeIdx, 0, memory_order_relaxed);
    atomic_store_explicit(&p->lastFrameCount, 512, memory_order_relaxed);
    atomic_store_explicit(&p->running, 1, memory_order_relaxed);

    OSStatus st = AudioDeviceCreateIOProcID(devID, miclink_ca_play_ioproc, p, &p->procID);
    if (st != noErr) {
        free(p->ring);
        free(p);
        if (outErr) *outErr = (int)st;
        return NULL;
    }
    st = AudioDeviceStart(devID, p->procID);
    if (st != noErr) {
        AudioDeviceDestroyIOProcID(devID, p->procID);
        free(p->ring);
        free(p);
        if (outErr) *outErr = (int)st;
        return NULL;
    }
    return p;
}

static uint32_t miclink_ca_play_write(miclink_ca_player* p, const float* samples, uint32_t count) {
    if (!p || !samples || count == 0) return 0;
    uint32_t w = atomic_load_explicit(&p->writeIdx, memory_order_relaxed);
    uint32_t r = atomic_load_explicit(&p->readIdx, memory_order_acquire);
    uint32_t freeSpace = MICLINK_CA_PLAY_RING_SIZE - (w - r);
    if (count > freeSpace) {
        count = freeSpace;
    }
    for (uint32_t i = 0; i < count; i++) {
        p->ring[(w + i) & MICLINK_CA_PLAY_RING_MASK] = samples[i];
    }
    atomic_store_explicit(&p->writeIdx, w + count, memory_order_release);
    return count;
}

static uint32_t miclink_ca_play_buffered(miclink_ca_player* p) {
    if (!p) return 0;
    uint32_t w = atomic_load_explicit(&p->writeIdx, memory_order_acquire);
    uint32_t r = atomic_load_explicit(&p->readIdx, memory_order_acquire);
    return w - r;
}

static uint32_t miclink_ca_play_last_frame_count(miclink_ca_player* p) {
    if (!p) return 512;
    return atomic_load_explicit(&p->lastFrameCount, memory_order_relaxed);
}

static void miclink_ca_play_stop_and_free(miclink_ca_player* p) {
    if (!p) return;
    atomic_store_explicit(&p->running, 0, memory_order_release);
    (void)AudioDeviceStop(p->devID, p->procID);
    (void)AudioDeviceDestroyIOProcID(p->devID, p->procID);
    free(p->ring);
    free(p);
}

// ============================================================================
// Direct CoreAudio HAL Capture (Lock-free C SPSC ring buffer, zero CGO in RT)
// ============================================================================

typedef struct {
    AudioDeviceID devID;
    AudioDeviceIOProcID procID;
    double deviceSR;
    uint32_t captureChannels; // 1 (mono) or 2 (stereo L,R for smartStereoToMono)
    float* ring;
    _Atomic uint32_t readIdx;
    _Atomic uint32_t writeIdx;
    _Atomic int running;
} miclink_ca_capture;

static OSStatus miclink_ca_cap_ioproc(
    AudioObjectID inDevice,
    const AudioTimeStamp* inNow,
    const AudioBufferList* inInputData,
    const AudioTimeStamp* inInputTime,
    AudioBufferList* outOutputData,
    const AudioTimeStamp* inOutputTime,
    void* inClientData
) {
    (void)inDevice;
    (void)inNow;
    (void)inInputTime;
    (void)outOutputData;
    (void)inOutputTime;

    miclink_ca_capture* c = (miclink_ca_capture*)inClientData;
    if (!c || !inInputData || inInputData->mNumberBuffers == 0) {
        return noErr;
    }
    if (!atomic_load_explicit(&c->running, memory_order_relaxed)) {
        return noErr;
    }

    const AudioBuffer* buf0 = &inInputData->mBuffers[0];
    if (!buf0->mData || buf0->mNumberChannels == 0) {
        return noErr;
    }
    const float* in0 = (const float*)buf0->mData;
    UInt32 ch0 = buf0->mNumberChannels;
    UInt32 frames = (buf0->mDataByteSize / (UInt32)sizeof(float)) / ch0;
    if (frames == 0) {
        return noErr;
    }

    uint32_t outCh = c->captureChannels;
    uint32_t needed = frames * outCh;
    uint32_t w = atomic_load_explicit(&c->writeIdx, memory_order_relaxed);
    uint32_t r = atomic_load_explicit(&c->readIdx, memory_order_acquire);
    uint32_t freeSpace = MICLINK_CA_CAP_RING_SIZE - (w - r);
    if (needed > freeSpace) {
        // Drop oldest excess by skipping this burst rather than racing readIdx or blocking RT thread.
        uint32_t fitFrames = freeSpace / outCh;
        if (fitFrames == 0) {
            return noErr;
        }
        frames = fitFrames;
        needed = frames * outCh;
    }

    if (outCh == 1) {
        for (UInt32 i = 0; i < frames; i++) {
            c->ring[(w + i) & MICLINK_CA_CAP_RING_MASK] = in0[i * ch0];
        }
    } else if (ch0 >= 2) {
        // Interleaved stereo or multi-channel: capture channels 0 and 1.
        for (UInt32 i = 0; i < frames; i++) {
            uint32_t base = i * ch0;
            c->ring[(w + i * 2) & MICLINK_CA_CAP_RING_MASK] = in0[base];
            c->ring[(w + i * 2 + 1) & MICLINK_CA_CAP_RING_MASK] = in0[base + 1];
        }
    } else if (inInputData->mNumberBuffers >= 2 && inInputData->mBuffers[1].mData) {
        // Non-interleaved stereo or multi-channel: buffer 0 = Left, buffer 1 = Right.
        const AudioBuffer* buf1 = &inInputData->mBuffers[1];
        const float* in1 = (const float*)buf1->mData;
        UInt32 ch1 = buf1->mNumberChannels > 0 ? buf1->mNumberChannels : 1;
        UInt32 frames1 = (buf1->mDataByteSize / (UInt32)sizeof(float)) / ch1;
        for (UInt32 i = 0; i < frames; i++) {
            float l = in0[i * ch0];
            float rVal = (i < frames1) ? in1[i * ch1] : l;
            c->ring[(w + i * 2) & MICLINK_CA_CAP_RING_MASK] = l;
            c->ring[(w + i * 2 + 1) & MICLINK_CA_CAP_RING_MASK] = rVal;
        }
    } else {
        for (UInt32 i = 0; i < frames; i++) {
            float s = in0[i * ch0];
            c->ring[(w + i * 2) & MICLINK_CA_CAP_RING_MASK] = s;
            c->ring[(w + i * 2 + 1) & MICLINK_CA_CAP_RING_MASK] = s;
        }
    }

    atomic_store_explicit(&c->writeIdx, w + needed, memory_order_release);
    return noErr;
}

static miclink_ca_capture* miclink_ca_cap_start(AudioDeviceID devID, uint32_t captureChannels, int* outErr) {
    if (outErr) *outErr = 0;
    if (miclink_ca_verify_float32_format(devID, kAudioDevicePropertyScopeInput) != 0) {
        if (outErr) *outErr = -20;
        return NULL;
    }
    double sr = miclink_ca_sample_rate(devID, kAudioDevicePropertyScopeInput);
    if (sr <= 0.0) {
        if (outErr) *outErr = -21;
        return NULL;
    }
    if (captureChannels != 2) {
        captureChannels = 1;
    }

    miclink_ca_capture* c = (miclink_ca_capture*)calloc(1, sizeof(miclink_ca_capture));
    if (!c) {
        if (outErr) *outErr = -22;
        return NULL;
    }
    c->ring = (float*)calloc(MICLINK_CA_CAP_RING_SIZE, sizeof(float));
    if (!c->ring) {
        free(c);
        if (outErr) *outErr = -23;
        return NULL;
    }
    c->devID = devID;
    c->deviceSR = sr;
    c->captureChannels = captureChannels;
    atomic_store_explicit(&c->readIdx, 0, memory_order_relaxed);
    atomic_store_explicit(&c->writeIdx, 0, memory_order_relaxed);
    atomic_store_explicit(&c->running, 1, memory_order_relaxed);

    OSStatus st = AudioDeviceCreateIOProcID(devID, miclink_ca_cap_ioproc, c, &c->procID);
    if (st != noErr) {
        free(c->ring);
        free(c);
        if (outErr) *outErr = (int)st;
        return NULL;
    }
    st = AudioDeviceStart(devID, c->procID);
    if (st != noErr) {
        AudioDeviceDestroyIOProcID(devID, c->procID);
        free(c->ring);
        free(c);
        if (outErr) *outErr = (int)st;
        return NULL;
    }
    return c;
}

static uint32_t miclink_ca_cap_read(miclink_ca_capture* c, float* dst, uint32_t maxFrames) {
    if (!c || !dst || maxFrames == 0) return 0;
    uint32_t ch = c->captureChannels;
    uint32_t r = atomic_load_explicit(&c->readIdx, memory_order_relaxed);
    uint32_t w = atomic_load_explicit(&c->writeIdx, memory_order_acquire);
    uint32_t availFrames = (w - r) / ch;
    uint32_t takeFrames = availFrames < maxFrames ? availFrames : maxFrames;
    uint32_t takeSamples = takeFrames * ch;
    for (uint32_t i = 0; i < takeSamples; i++) {
        dst[i] = c->ring[(r + i) & MICLINK_CA_CAP_RING_MASK];
    }
    atomic_store_explicit(&c->readIdx, r + takeSamples, memory_order_release);
    return takeFrames;
}

static void miclink_ca_cap_stop_io(miclink_ca_capture* c) {
    if (!c) return;
    atomic_store_explicit(&c->running, 0, memory_order_release);
    (void)AudioDeviceStop(c->devID, c->procID);
    (void)AudioDeviceDestroyIOProcID(c->devID, c->procID);
}

static void miclink_ca_cap_free(miclink_ca_capture* c) {
    if (!c) return;
    free(c->ring);
    free(c);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/h4rv9y/mic-link/internal/protocol"
)

// CoreAudioEngine implements Engine directly on macOS CoreAudio HAL without miniaudio/malgo.
// All real-time audio IOProcs execute in pure C with lock-free SPSC ring buffers, avoiding
// AUHAL slice drops and CGO/mutex overhead on real-time audio threads.
type CoreAudioEngine struct {
	mu     sync.Mutex
	closed bool
}

// NewEngine returns the native macOS CoreAudio audio engine.
func NewEngine() Engine {
	return NewCoreAudioEngine()
}

// NewCoreAudioEngine creates a native CoreAudio HAL engine.
func NewCoreAudioEngine() *CoreAudioEngine {
	return &CoreAudioEngine{}
}

// Close marks the engine closed.
func (e *CoreAudioEngine) Close() error {
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
	return nil
}

type caDevice struct {
	id               C.AudioDeviceID
	uid              string
	name             string
	inputChannels    int
	outputChannels   int
	isDefaultInput   bool
	isDefaultOutput  bool
	inputSampleRate  float64
	outputSampleRate float64
}

func (e *CoreAudioEngine) listAllDevices() ([]caDevice, error) {
	e.mu.Lock()
	closed := e.closed
	e.mu.Unlock()
	if closed {
		return nil, errors.New("audio engine closed")
	}

	var cList *C.miclink_ca_device_info
	var cCount C.int
	if rc := C.miclink_ca_list_devices(&cList, &cCount); rc != 0 {
		return nil, fmt.Errorf("枚举 CoreAudio 设备失败 (code=%d)", int(rc))
	}
	if cList == nil || cCount <= 0 {
		return nil, nil
	}
	defer C.free(unsafe.Pointer(cList))

	raw := unsafe.Slice(cList, int(cCount))
	out := make([]caDevice, 0, len(raw))
	for _, d := range raw {
		name := strings.TrimSpace(C.GoString(&d.name[0]))
		if name == "" {
			continue
		}
		uid := strings.TrimSpace(C.GoString(&d.uid[0]))
		if uid == "" {
			uid = fmt.Sprintf("coreaudio-%d", uint32(d.id))
		}
		out = append(out, caDevice{
			id:               d.id,
			uid:              uid,
			name:             name,
			inputChannels:    int(d.inputChannels),
			outputChannels:   int(d.outputChannels),
			isDefaultInput:   d.isDefaultInput != 0,
			isDefaultOutput:  d.isDefaultOutput != 0,
			inputSampleRate:  float64(d.inputSampleRate),
			outputSampleRate: float64(d.outputSampleRate),
		})
	}
	return out, nil
}

// ListCaptureDevices enumerates all active CoreAudio input devices.
func (e *CoreAudioEngine) ListCaptureDevices() ([]DeviceInfo, error) {
	all, err := e.listAllDevices()
	if err != nil {
		return nil, err
	}
	out := make([]DeviceInfo, 0, len(all))
	for _, d := range all {
		if d.inputChannels <= 0 {
			continue
		}
		out = append(out, DeviceInfo{
			ID:        d.uid,
			Name:      d.name,
			Kind:      DeviceKindCapture,
			IsDefault: d.isDefaultInput,
			IsVirtual: IsAnyVirtualAudioName(d.name),
		})
	}
	return out, nil
}

// ListPlaybackDevices enumerates all active CoreAudio output devices.
func (e *CoreAudioEngine) ListPlaybackDevices() ([]DeviceInfo, error) {
	all, err := e.listAllDevices()
	if err != nil {
		return nil, err
	}
	out := make([]DeviceInfo, 0, len(all))
	for _, d := range all {
		if d.outputChannels <= 0 {
			continue
		}
		out = append(out, DeviceInfo{
			ID:        d.uid,
			Name:      d.name,
			Kind:      DeviceKindPlayback,
			IsDefault: d.isDefaultOutput,
			IsVirtual: IsAnyVirtualAudioName(d.name),
		})
	}
	return out, nil
}

// Diagnose inspects physical microphones, BlackHole virtual loopback readiness, and permissions.
func (e *CoreAudioEngine) Diagnose() Diagnostics {
	permState, permDetail := CheckMicrophonePermission()
	diag := Diagnostics{
		VirtualDriverStatus: DriverNotInstalled,
		VirtualDriverName:   DefaultVirtualDriverName(),
		VirtualInputName:    DefaultVirtualInputName(),
		VirtualInstallURL:   VirtualDriverInstallURL(),
		PermissionState:     permState,
		PermissionDetail:    permDetail,
	}

	all, err := e.listAllDevices()
	if err != nil {
		diag.AudioInitError = err.Error()
		diag.VirtualDriverStatus = DriverPermissionError
		diag.VirtualDriverDetail = "枚举音频设备失败：" + diag.AudioInitError
		return diag
	}

	var virtualCaptures []caDevice
	var virtualPlaybacks []caDevice
	for _, d := range all {
		if d.inputChannels > 0 {
			dev := DeviceInfo{
				ID:        d.uid,
				Name:      d.name,
				Kind:      DeviceKindCapture,
				IsDefault: d.isDefaultInput,
				IsVirtual: IsAnyVirtualAudioName(d.name),
			}
			diag.AllCaptureDevices = append(diag.AllCaptureDevices, dev)
			if !dev.IsVirtual {
				diag.PhysicalMics = append(diag.PhysicalMics, dev)
			}
			if IsVirtualCaptureName(d.name) {
				virtualCaptures = append(virtualCaptures, d)
			}
		}
		if d.outputChannels > 0 {
			dev := DeviceInfo{
				ID:        d.uid,
				Name:      d.name,
				Kind:      DeviceKindPlayback,
				IsDefault: d.isDefaultOutput,
				IsVirtual: IsAnyVirtualAudioName(d.name),
			}
			diag.PlaybackDevices = append(diag.PlaybackDevices, dev)
			if IsVirtualPlaybackName(d.name) {
				virtualPlaybacks = append(virtualPlaybacks, d)
				diag.VirtualOutputs = append(diag.VirtualOutputs, dev)
			}
		}
	}

	switch {
	case len(virtualPlaybacks) == 0 && len(virtualCaptures) == 0:
		diag.VirtualDriverStatus = DriverNotInstalled
		diag.VirtualDriverDetail = fmt.Sprintf("未检测到 %s，请先安装虚拟声卡或改用扬声器试听", diag.VirtualDriverName)
	case len(virtualPlaybacks) == 0 || len(virtualCaptures) == 0:
		diag.VirtualDriverStatus = DriverPartialLoopback
		if len(virtualPlaybacks) > 0 {
			diag.VirtualDriverName = virtualPlaybacks[0].name
		}
		diag.VirtualDriverDetail = fmt.Sprintf("仅检测到部分 %s 输入/输出回路，请检查系统声音设置或重新安装驱动", diag.VirtualDriverName)
	default:
		chosenPlay := chooseBestVirtualCA(virtualPlaybacks)
		chosenCap := chooseBestVirtualCA(virtualCaptures)
		diag.VirtualDriverName = chosenPlay.name
		diag.VirtualInputName = chosenCap.name

		if rc := C.miclink_ca_probe_output_48k(chosenPlay.id); rc != 0 {
			diag.VirtualDriverStatus = DriverOpenFailed
			diag.VirtualDriverDetail = fmt.Sprintf("检测到 %s，但 48 kHz 输出不可用 (code=%d)", diag.VirtualDriverName, int(rc))
		} else {
			diag.VirtualDriverStatus = DriverReady
			diag.VirtualDriverDetail = fmt.Sprintf("%s 输出可用 · 48 kHz", diag.VirtualDriverName)
		}
	}

	return diag
}

func chooseBestVirtualCA(devices []caDevice) caDevice {
	for _, d := range devices {
		if strings.Contains(strings.ToLower(d.name), "2ch") {
			return d
		}
	}
	return devices[0]
}

type coreAudioCaptureStream struct {
	name      string
	cap       *C.miclink_ca_capture
	stopCh    chan struct{}
	pumpDone  chan struct{}
	closeOnce sync.Once
}

func (s *coreAudioCaptureStream) DeviceName() string { return s.name }

func (s *coreAudioCaptureStream) Close() error {
	s.closeOnce.Do(func() {
		if s.cap != nil {
			C.miclink_ca_cap_stop_io(s.cap)
		}
		close(s.stopCh)
		<-s.pumpDone
		if s.cap != nil {
			C.miclink_ca_cap_free(s.cap)
			s.cap = nil
		}
	})
	return nil
}

// StartCapture opens the selected (or default physical) microphone directly via CoreAudio HAL,
// applies smart stereo-to-mono mixing and transparent 48 kHz resampling, and emits 10ms PCM16 frames.
func (e *CoreAudioEngine) StartCapture(deviceName string, route *AudioRoute, meter *LevelMeter, onFrame func(pcm16 []byte)) (CaptureStream, error) {
	all, err := e.listAllDevices()
	if err != nil {
		return nil, err
	}
	var captures []caDevice
	for _, d := range all {
		if d.inputChannels > 0 {
			captures = append(captures, d)
		}
	}
	if len(captures) == 0 {
		return nil, errors.New("未检测到可用的麦克风设备")
	}

	var chosen *caDevice
	wanted := strings.TrimSpace(deviceName)
	if wanted != "" {
		for i := range captures {
			if captures[i].name == wanted {
				chosen = &captures[i]
				break
			}
		}
	}
	if chosen == nil {
		for i := range captures {
			if captures[i].isDefaultInput && !IsAnyVirtualAudioName(captures[i].name) {
				chosen = &captures[i]
				break
			}
		}
	}
	if chosen == nil {
		for i := range captures {
			if !IsAnyVirtualAudioName(captures[i].name) {
				chosen = &captures[i]
				break
			}
		}
	}
	if chosen == nil {
		chosen = &captures[0]
	}

	capCh := uint32(1)
	if chosen.inputChannels >= 2 {
		capCh = 2
	}

	var cErr C.int
	capHandle := C.miclink_ca_cap_start(chosen.id, C.uint32_t(capCh), &cErr)
	if capHandle == nil {
		return nil, fmt.Errorf("无法打开麦克风 %q (CoreAudio code=%d)", chosen.name, int(cErr))
	}

	stream := &coreAudioCaptureStream{
		name:     chosen.name,
		cap:      capHandle,
		stopCh:   make(chan struct{}),
		pumpDone: make(chan struct{}),
	}

	deviceSR := float64(capHandle.deviceSR)
	resampler := newMonoLinearResampler(deviceSR, float64(SampleRate))

	go func() {
		defer close(stream.pumpDone)
		const maxReadFrames = 2048
		rawBuf := make([]float32, maxReadFrames*int(capCh))
		monoBuf := make([]float32, maxReadFrames)
		resampledBuf := make([]float32, 0, maxReadFrames*2)
		var acc [FrameSamples]float32
		accLen := 0
		pcmBuf := make([]byte, FrameBytesPCM16)
		var leftEnv, rightEnv float64
		curWL, curWR := float32(0.5), float32(0.5)

		ticker := time.NewTicker(4 * time.Millisecond)
		defer ticker.Stop()

		drain := func() {
			for {
				n := int(C.miclink_ca_cap_read(capHandle, (*C.float)(unsafe.Pointer(&rawBuf[0])), maxReadFrames))
				if n <= 0 {
					return
				}
				var mono []float32
				if capCh == 2 {
					mono = monoBuf[:n]
					curWL, curWR, leftEnv, rightEnv = smartStereoToMono(mono, rawBuf[:n*2], curWL, curWR, leftEnv, rightEnv)
				} else {
					mono = rawBuf[:n]
				}

				resampledBuf = resampler.Process(resampledBuf, mono)
				offset := 0
				for offset < len(resampledBuf) {
					need := FrameSamples - accLen
					take := len(resampledBuf) - offset
					if take > need {
						take = need
					}
					copy(acc[accLen:accLen+take], resampledBuf[offset:offset+take])
					accLen += take
					offset += take
					if accLen == FrameSamples {
						accLen = 0
						if route != nil {
							route.Process(acc[:])
						}
						if meter != nil {
							if route != nil && route.Muted() {
								meter.PushSilence()
							} else {
								meter.Push(acc[:])
							}
						}
						Float32ToPCM16LE(pcmBuf, acc[:])
						if onFrame != nil {
							onFrame(pcmBuf)
						}
					}
				}
			}
		}

		for {
			select {
			case <-stream.stopCh:
				return
			case <-ticker.C:
				drain()
			}
		}
	}()

	return stream, nil
}

type coreAudioPlaybackStream struct {
	name       string
	detail     string
	player     *C.miclink_ca_player
	stopCh     chan struct{}
	feederDone chan struct{}
	closeOnce  sync.Once
}

func (s *coreAudioPlaybackStream) DeviceName() string   { return s.name }
func (s *coreAudioPlaybackStream) DeviceDetail() string { return s.detail }

func (s *coreAudioPlaybackStream) Close() error {
	s.closeOnce.Do(func() {
		close(s.stopCh)
		<-s.feederDone
		if s.player != nil {
			C.miclink_ca_play_stop_and_free(s.player)
			s.player = nil
		}
	})
	return nil
}

// StartPlayback opens either BlackHole virtual loopback or a physical speaker directly via
// CoreAudio HAL AudioDeviceCreateIOProcID and a lock-free C SPSC ring buffer.
func (e *CoreAudioEngine) StartPlayback(receiveMode string, preferredDeviceName string, jitter *JitterBuffer, route *AudioRoute, meter *LevelMeter) (PlaybackStream, error) {
	all, err := e.listAllDevices()
	if err != nil {
		return nil, err
	}
	var playbacks []caDevice
	for _, d := range all {
		if d.outputChannels > 0 {
			playbacks = append(playbacks, d)
		}
	}
	if len(playbacks) == 0 {
		return nil, errors.New("未检测到可用的音频输出设备")
	}

	var chosen *caDevice
	resolvedName := ""
	resolvedDetail := ""
	trySetSR := 0

	if receiveMode == protocol.ReceiveModeVirtual {
		var virtuals []caDevice
		for _, p := range playbacks {
			if IsVirtualPlaybackName(p.name) {
				virtuals = append(virtuals, p)
			}
		}
		if len(virtuals) == 0 {
			return nil, fmt.Errorf("未检测到虚拟声卡 %s，请先安装或切换到扬声器试听", DefaultVirtualDriverName())
		}
		best := chooseBestVirtualCA(virtuals)
		if preferred := strings.TrimSpace(preferredDeviceName); preferred != "" {
			for _, v := range virtuals {
				if v.name == preferred {
					best = v
					break
				}
			}
		}
		chosen = &best
		resolvedName = best.name
		resolvedDetail = resolvedName + " · 48 kHz"
		trySetSR = 1
	} else {
		if preferred := strings.TrimSpace(preferredDeviceName); preferred != "" {
			for i := range playbacks {
				if playbacks[i].name == preferred && !IsAnyVirtualAudioName(playbacks[i].name) {
					chosen = &playbacks[i]
					break
				}
			}
		}
		if chosen == nil {
			for i := range playbacks {
				if playbacks[i].isDefaultOutput && !IsAnyVirtualAudioName(playbacks[i].name) {
					chosen = &playbacks[i]
					break
				}
			}
		}
		if chosen == nil {
			for i := range playbacks {
				if !IsAnyVirtualAudioName(playbacks[i].name) {
					chosen = &playbacks[i]
					break
				}
			}
		}
		if chosen == nil {
			chosen = &playbacks[0]
		}
		resolvedName = chosen.name
		resolvedDetail = "本机扬声器试听 · 48 kHz"
	}

	var cErr C.int
	player := C.miclink_ca_play_start(chosen.id, C.double(SampleRate), C.int(trySetSR), &cErr)
	if player == nil {
		return nil, fmt.Errorf("无法打开输出设备 %q (CoreAudio code=%d)", resolvedName, int(cErr))
	}

	stream := &coreAudioPlaybackStream{
		name:       resolvedName,
		detail:     resolvedDetail,
		player:     player,
		stopCh:     make(chan struct{}),
		feederDone: make(chan struct{}),
	}

	deviceSR := float64(player.deviceSR)
	resampler := newMonoLinearResampler(float64(SampleRate), deviceSR)
	adapter := NewPlaybackAdapter(jitter)

	go func() {
		defer close(stream.feederDone)
		var frame [FrameSamples]float32
		resampled := make([]float32, 0, FrameSamples*2)
		ticker := time.NewTicker(3 * time.Millisecond)
		defer ticker.Stop()

		pump := func() {
			lastFC := int(C.miclink_ca_play_last_frame_count(player))
			if lastFC < 512 {
				lastFC = 512
			}
			target := lastFC * 2
			if target < 1024 {
				target = 1024
			}
			if target > 16384 {
				target = 16384
			}

			buffered := int(C.miclink_ca_play_buffered(player))
			for buffered < target {
				gotAudio := adapter.Read(frame[:])
				if route != nil {
					route.Process(frame[:])
				}
				if meter != nil {
					if gotAudio && (route == nil || !route.Muted()) {
						meter.Push(frame[:])
					} else {
						meter.PushSilence()
					}
				}
				resampled = resampler.Process(resampled, frame[:])
				if len(resampled) == 0 {
					continue
				}
				written := int(C.miclink_ca_play_write(player, (*C.float)(unsafe.Pointer(&resampled[0])), C.uint32_t(len(resampled))))
				if written <= 0 {
					break
				}
				buffered += written
			}
		}

		pump()
		for {
			select {
			case <-stream.stopCh:
				return
			case <-ticker.C:
				pump()
			}
		}
	}()

	return stream, nil
}

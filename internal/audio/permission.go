package audio

import (
	"context"
	"errors"

	"github.com/egoist/mygo/plugins/permissionflow"
)

// PermissionState represents the OS microphone permission state.
type PermissionState string

const (
	PermissionGranted       PermissionState = "granted"
	PermissionDenied        PermissionState = "denied"
	PermissionNotDetermined PermissionState = "not_determined"
	PermissionUnknown       PermissionState = "unknown"
)

// CheckMicrophonePermission checks the current OS microphone permission without prompting.
func CheckMicrophonePermission() (PermissionState, string) {
	st, err := permissionflow.Check(permissionflow.Microphone)
	if errors.Is(err, errors.ErrUnsupported) {
		return PermissionGranted, "系统无需单独麦克风授权"
	}
	if err != nil {
		return PermissionUnknown, "无法检查麦克风权限：" + err.Error()
	}
	return mapPermissionStatus(st)
}

// RequestMicrophonePermission asks the OS for microphone access.
// Must NOT be called from the main UI thread.
func RequestMicrophonePermission(ctx context.Context) (PermissionState, string, error) {
	st, err := permissionflow.Request(ctx, permissionflow.Microphone)
	if errors.Is(err, errors.ErrUnsupported) {
		return PermissionGranted, "系统无需单独麦克风授权", nil
	}
	if errors.Is(err, permissionflow.ErrUsageDescription) {
		// When running unpackaged via `go run`, macOS Info.plist may lack NSMicrophoneUsageDescription.
		// CoreAudio itself may still prompt or allow when launched from Terminal.
		return PermissionUnknown, "未打包运行环境无法弹出系统授权框，将依赖宿主终端权限", err
	}
	if err != nil {
		return PermissionUnknown, "请求麦克风权限失败：" + err.Error(), err
	}
	state, detail := mapPermissionStatus(st)
	return state, detail, nil
}

// OpenMicrophoneSettings opens the OS Privacy & Security page for microphone access.
func OpenMicrophoneSettings() error {
	return permissionflow.OpenSettings(permissionflow.Microphone)
}

func mapPermissionStatus(st permissionflow.Status) (PermissionState, string) {
	switch st {
	case permissionflow.Granted:
		return PermissionGranted, "麦克风权限已允许"
	case permissionflow.Denied:
		return PermissionDenied, "麦克风权限已被拒绝，请在系统设置中允许 MicLink"
	case permissionflow.NotDetermined:
		return PermissionNotDetermined, "尚未授予麦克风权限，首次使用时将请求授权"
	default:
		return PermissionUnknown, "麦克风权限状态待确认"
	}
}

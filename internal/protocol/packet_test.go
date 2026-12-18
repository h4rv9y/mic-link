package protocol

import (
	"bytes"
	"errors"
	"testing"
)

func TestEncodeDecodeAudioPacket(t *testing.T) {
	payload := make([]byte, FrameBytesPCM16)
	for i := range payload {
		payload[i] = byte(i % 251)
	}

	orig := AudioPacket{
		Version:        ProtocolVersion,
		MessageType:    PacketTypeAudio,
		SessionID:      0x0102030405060708,
		Sequence:       42,
		MediaTimestamp: 42 * FrameSamples,
		Payload:        payload,
	}

	raw, err := EncodePacket(nil, orig)
	if err != nil {
		t.Fatalf("EncodePacket failed: %v", err)
	}
	if len(raw) != PacketHeaderSize+FrameBytesPCM16 {
		t.Fatalf("unexpected encoded length: got %d want %d", len(raw), PacketHeaderSize+FrameBytesPCM16)
	}
	if len(raw) > MaxDatagramSize {
		t.Fatalf("packet exceeds 1400-byte MTU limit: %d", len(raw))
	}

	decoded, err := DecodePacket(raw)
	if err != nil {
		t.Fatalf("DecodePacket failed: %v", err)
	}
	if decoded.Version != orig.Version ||
		decoded.MessageType != orig.MessageType ||
		decoded.SessionID != orig.SessionID ||
		decoded.Sequence != orig.Sequence ||
		decoded.MediaTimestamp != orig.MediaTimestamp {
		t.Fatalf("header mismatch: got %+v want %+v", decoded, orig)
	}
	if !bytes.Equal(decoded.Payload, orig.Payload) {
		t.Fatalf("payload mismatch")
	}
}

func TestPacketValidationErrors(t *testing.T) {
	if _, err := EncodePacket(nil, AudioPacket{Payload: make([]byte, MaxDatagramSize)}); !errors.Is(err, ErrPacketTooLarge) {
		t.Fatalf("expected ErrPacketTooLarge, got %v", err)
	}
	if _, err := DecodePacket([]byte("short")); !errors.Is(err, ErrPacketTooShort) {
		t.Fatalf("expected ErrPacketTooShort, got %v", err)
	}

	raw, _ := EncodePacket(nil, AudioPacket{SessionID: 1, Payload: make([]byte, 10)})
	raw[0] = 'X'
	if _, err := DecodePacket(raw); !errors.Is(err, ErrBadMagic) {
		t.Fatalf("expected ErrBadMagic, got %v", err)
	}

	raw, _ = EncodePacket(nil, AudioPacket{SessionID: 1, Payload: make([]byte, 10)})
	raw[2] = 99
	if _, err := DecodePacket(raw); !errors.Is(err, ErrBadVersion) {
		t.Fatalf("expected ErrBadVersion, got %v", err)
	}

	raw, _ = EncodePacket(nil, AudioPacket{SessionID: 1, Payload: make([]byte, 10)})
	raw = raw[:len(raw)-2]
	if _, err := DecodePacket(raw); !errors.Is(err, ErrBadLength) {
		t.Fatalf("expected ErrBadLength, got %v", err)
	}
}

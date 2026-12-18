package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	PacketMagic0 byte = 'M'
	PacketMagic1 byte = 'L'

	PacketHeaderSize = 26
	MaxDatagramSize  = 1400

	PacketTypeAudio   byte = 1
	PacketTypeSilence byte = 2
)

var (
	ErrPacketTooShort = errors.New("protocol: udp packet shorter than header")
	ErrPacketTooLarge = errors.New("protocol: udp packet exceeds 1400 byte limit")
	ErrBadMagic       = errors.New("protocol: invalid packet magic")
	ErrBadVersion     = errors.New("protocol: unsupported packet version")
	ErrBadLength      = errors.New("protocol: payload length mismatch")
)

// AudioPacket represents one UDP audio frame with metadata header.
type AudioPacket struct {
	Version        byte
	MessageType    byte
	SessionID      uint64
	Sequence       uint32
	MediaTimestamp uint64
	Payload        []byte
}

// EncodePacket writes pkt into dst and returns the populated subslice.
// dst must have capacity >= PacketHeaderSize + len(pkt.Payload).
func EncodePacket(dst []byte, pkt AudioPacket) ([]byte, error) {
	total := PacketHeaderSize + len(pkt.Payload)
	if total > MaxDatagramSize {
		return nil, fmt.Errorf("%w: %d bytes", ErrPacketTooLarge, total)
	}
	if cap(dst) < total {
		dst = make([]byte, total)
	} else {
		dst = dst[:total]
	}

	version := pkt.Version
	if version == 0 {
		version = ProtocolVersion
	}
	msgType := pkt.MessageType
	if msgType == 0 {
		msgType = PacketTypeAudio
	}

	dst[0] = PacketMagic0
	dst[1] = PacketMagic1
	dst[2] = version
	dst[3] = msgType
	binary.BigEndian.PutUint64(dst[4:12], pkt.SessionID)
	binary.BigEndian.PutUint32(dst[12:16], pkt.Sequence)
	binary.BigEndian.PutUint64(dst[16:24], pkt.MediaTimestamp)
	binary.BigEndian.PutUint16(dst[24:26], uint16(len(pkt.Payload)))
	copy(dst[PacketHeaderSize:], pkt.Payload)
	return dst, nil
}

// DecodePacket parses a raw UDP datagram into an AudioPacket.
// The returned Payload aliases raw; callers that retain it must copy it.
func DecodePacket(raw []byte) (AudioPacket, error) {
	if len(raw) < PacketHeaderSize {
		return AudioPacket{}, ErrPacketTooShort
	}
	if len(raw) > MaxDatagramSize {
		return AudioPacket{}, ErrPacketTooLarge
	}
	if raw[0] != PacketMagic0 || raw[1] != PacketMagic1 {
		return AudioPacket{}, ErrBadMagic
	}
	if raw[2] != ProtocolVersion {
		return AudioPacket{}, fmt.Errorf("%w: %d", ErrBadVersion, raw[2])
	}
	payloadLen := int(binary.BigEndian.Uint16(raw[24:26]))
	if PacketHeaderSize+payloadLen != len(raw) {
		return AudioPacket{}, fmt.Errorf("%w: header=%d actual=%d", ErrBadLength, payloadLen, len(raw)-PacketHeaderSize)
	}

	return AudioPacket{
		Version:        raw[2],
		MessageType:    raw[3],
		SessionID:      binary.BigEndian.Uint64(raw[4:12]),
		Sequence:       binary.BigEndian.Uint32(raw[12:16]),
		MediaTimestamp: binary.BigEndian.Uint64(raw[16:24]),
		Payload:        raw[PacketHeaderSize:],
	}, nil
}

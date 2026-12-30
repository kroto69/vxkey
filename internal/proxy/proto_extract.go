package proxy

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// Full gRPC method names used by virtax. Extend this map only after tracing the
// real client; deny-by-default makes an unfilled entry fail closed.
const (
	MethodMachineGet    = "/virtax.control.machine.Machine/Get"
	MethodMachineRemove = "/virtax.control.machine.Machine/Remove"
	MethodInsideExec    = "/virtax.control.inside.Inside/Exec"
	MethodDiskCopy      = "/virtax.control.disk.Disk/Copy"
	MethodSecretGet     = "/virtax.control.secret.Secret/Get"
)

// Extract returns the resource kind and ID named by the first request message.
// ok is false when the method has no object rule. An error means the method is
// mapped but the request could not be decoded, which the policy must deny.
func Extract(method string, msg []byte) (kind, target string, ok bool, err error) {
	switch method {
	case MethodMachineGet, MethodMachineRemove:
		s, err := stringField(msg, 1)
		if err != nil {
			return "", "", true, err
		}
		return "machine", s, true, nil
	case MethodDiskCopy:
		s, err := stringField(msg, 1)
		if err != nil {
			return "", "", true, err
		}
		return "disk", s, true, nil
	case MethodSecretGet:
		ref, err := bytesField(msg, 1)
		if err != nil {
			return "", "", true, fmt.Errorf("SecretRef: %w", err)
		}
		store, err := stringField(ref, 1)
		if err != nil {
			return "", "", true, fmt.Errorf("SecretRef.store: %w", err)
		}
		name, err := stringField(ref, 2)
		if err != nil {
			return "", "", true, fmt.Errorf("SecretRef.name: %w", err)
		}
		return "secret", store + "/" + name, true, nil
	case MethodInsideExec:
		// ExecRequest{ oneof request { ExecStart start = 1; ... } }
		start, err := bytesField(msg, 1)
		if err != nil {
			return "", "", true, fmt.Errorf("ExecRequest.start: %w", err)
		}
		machine, err := stringField(start, 1)
		if err != nil {
			return "", "", true, fmt.Errorf("ExecStart.machine: %w", err)
		}
		return "machine", machine, true, nil
	default:
		return "", "", false, nil
	}
}

func stringField(msg []byte, num int) (string, error) {
	b, err := bytesField(msg, num)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", errors.New("string field is not UTF-8")
	}
	if len(b) == 0 {
		return "", errors.New("string field is empty")
	}
	return string(b), nil
}

// bytesField finds the first length-delimited field with the wanted number.
func bytesField(msg []byte, num int) ([]byte, error) {
	for len(msg) > 0 {
		key, n, err := readVarint(msg)
		if err != nil {
			return nil, err
		}
		msg = msg[n:]
		field := int(key >> 3)
		wire := int(key & 7)
		if field == 0 {
			return nil, errors.New("field number 0")
		}
		switch wire {
		case 0: // varint
			_, n, err := readVarint(msg)
			if err != nil {
				return nil, err
			}
			msg = msg[n:]
		case 1: // fixed64
			if len(msg) < 8 {
				return nil, errors.New("truncated fixed64")
			}
			msg = msg[8:]
		case 2: // length-delimited
			size, n, err := readVarint(msg)
			if err != nil {
				return nil, err
			}
			msg = msg[n:]
			if size > uint64(len(msg)) {
				return nil, errors.New("truncated length-delimited field")
			}
			value := msg[:size]
			if field == num {
				return value, nil
			}
			msg = msg[size:]
		case 5: // fixed32
			if len(msg) < 4 {
				return nil, errors.New("truncated fixed32")
			}
			msg = msg[4:]
		default:
			return nil, fmt.Errorf("unsupported wire type %d", wire)
		}
	}
	return nil, fmt.Errorf("field %d not found", num)
}

func readVarint(b []byte) (uint64, int, error) {
	var v uint64
	for i := 0; i < len(b) && i < 10; i++ {
		c := b[i]
		if i == 9 && c > 1 {
			return 0, 0, errors.New("varint overflow")
		}
		v |= uint64(c&0x7f) << (7 * i)
		if c < 0x80 {
			return v, i + 1, nil
		}
	}
	return 0, 0, errors.New("truncated varint")
}

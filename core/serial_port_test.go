package core

import (
	"errors"
	"testing"
)

func TestSerialOpenErrorWrapping(t *testing.T) {
	cause := errors.New("port unavailable")
	err := wrapSerialOpenError("COM5", cause)
	var openErr *SerialOpenError
	if !errors.As(err, &openErr) || openErr.Port != "COM5" || !errors.Is(err, cause) {
		t.Fatalf("lost port or underlying cause: %v", err)
	}
	if wrapSerialOpenError("COM5", err) != err || wrapSerialOpenError("COM5", nil) != nil {
		t.Fatal("unexpected rewrap or nil handling")
	}
}

func TestPortDescriptionLookup(t *testing.T) {
	descriptions := map[string]string{"/dev/ttyUSB0": "USB", "COM5": "CH340"}
	for name, want := range map[string]string{"/dev/ttyUSB0": "USB", "com5": "CH340", "COM6": ""} {
		if got := lookupPortDescription(descriptions, name); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

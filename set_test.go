package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"strings"
	"testing"
)

// These helpers swap the global logger and sendPropertyReport, so tests that
// use them must not call t.Parallel.
func captureDryRun(t *testing.T, run func() error, packet []byte) {
	t.Helper()
	var output bytes.Buffer
	previousOutput := log.Writer()
	log.SetOutput(&output)
	t.Cleanup(func() { log.SetOutput(previousOutput) })

	previousSend := sendPropertyReport
	sends := 0
	sendPropertyReport = func(uint16, []byte) error {
		sends++
		return nil
	}
	t.Cleanup(func() { sendPropertyReport = previousSend })

	if err := run(); err != nil {
		t.Fatalf("dry run error = %v", err)
	}
	if sends != 0 {
		t.Errorf("dry run sent %d reports, want none", sends)
	}

	report := make([]byte, 193)
	copy(report, []byte{0x00, 0x40, 0xc6, 0, 0, 0, 0, 0x20, 0, 0x6e, 0, 0x80})
	copy(report[0x41:], packet)
	if !strings.HasSuffix(output.String(), "Would have sent:\n"+hex.Dump(report)+"\n") {
		t.Errorf("dry-run output does not match expected report:\n%s", output.String())
	}
}

// failOnSend makes any attempt to reach the monitor fail the test.
func failOnSend(t *testing.T) {
	t.Helper()
	previousSend := sendPropertyReport
	sendPropertyReport = func(code uint16, _ []byte) error {
		t.Errorf("unexpected send of property %#x", code)
		return errors.New("unexpected send")
	}
	t.Cleanup(func() { sendPropertyReport = previousSend })
}

// testProperties uses the real table so that named values in parseSetValue
// stay in sync with the property names in main.go.
func testProperties() map[string]Property {
	properties := make(map[string]Property)
	for _, p := range defaultProperties() {
		properties[p.Name] = p
	}
	return properties
}

func TestParseInputName(t *testing.T) {
	tests := []struct {
		input string
		want  uint16
	}{
		{input: "hdmi1", want: 0},
		{input: "HDMI-2", want: 1},
		{input: "display port", want: 2},
		{input: "dp", want: 2},
		{input: "usb-c", want: 3},
		{input: "type_c", want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseInputName(tt.input)
			if err != nil {
				t.Fatalf("parseInputName(%q) error = %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("parseInputName(%q) = %d, want %d", tt.input, got, tt.want)
			}
		})
	}

	t.Run("unknown", func(t *testing.T) {
		_, err := parseInputName("vga")
		if err == nil || !strings.Contains(err.Error(), `unknown input "vga"`) {
			t.Fatalf("parseInputName(\"vga\") error = %v, want unknown input error", err)
		}
	})
}

func TestParseSetValue(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  uint16
	}{
		{name: "colour-mode", input: "warm", want: 2},
		{name: "colour-mode", input: "2", want: 2},
		// parseSetValue only parses; runSetCommand applies the property's range.
		{name: "colour-mode", input: "65535", want: 65535},
		{name: "counter", input: "ON", want: 1},
		{name: "timer", input: "countdown", want: 2},
		{name: "timer-pause", input: "resume", want: 1},
		{name: "kvm-switch", input: "usb-c", want: 1},
		{name: "crosshair", input: "off", want: 0},
		{name: "brightness", input: "0x32", want: 50},
	}

	for _, tt := range tests {
		t.Run(tt.name+"_"+tt.input, func(t *testing.T) {
			got, err := parseSetValue(tt.name, tt.input)
			if err != nil {
				t.Fatalf("parseSetValue(%q, %q) error = %v", tt.name, tt.input, err)
			}
			if got != tt.want {
				t.Errorf("parseSetValue(%q, %q) = %d, want %d", tt.name, tt.input, got, tt.want)
			}
		})
	}

	for _, tt := range []struct {
		name  string
		input string
	}{
		{name: "colour-mode", input: "hot"},
		{name: "brightness", input: "-1"},
		{name: "brightness", input: "65536"},
	} {
		t.Run(tt.name+"_"+tt.input, func(t *testing.T) {
			_, err := parseSetValue(tt.name, tt.input)
			want := fmt.Sprintf("invalid value %q for %s", tt.input, tt.name)
			if err == nil || err.Error() != want {
				t.Errorf("parseSetValue(%q, %q) error = %v, want %q", tt.name, tt.input, err, want)
			}
		})
	}
}

func TestRunSetCommandDryRun(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		packet []byte
	}{
		{
			name:   "named property",
			args:   []string{"-n", "brightness", "50"},
			packet: []byte{0x51, 0x84, 0x03, 0x10, 0x00, 0x32},
		},
		{
			name:   "input alias and named value",
			args:   []string{"-n", "input=usb-c"},
			packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x2d, 0x00, 0x03},
		},
		{
			name:   "mixed-case property name",
			args:   []string{"-n", "Brightness", "50"},
			packet: []byte{0x51, 0x84, 0x03, 0x10, 0x00, 0x32},
		},
		{
			name:   "numeric property code",
			args:   []string{"-n", "0x10=50"},
			packet: []byte{0x51, 0x84, 0x03, 0x10, 0x00, 0x32},
		},
		{
			name:   "unknown numeric code",
			args:   []string{"-n", "0x99=1"},
			packet: []byte{0x51, 0x84, 0x03, 0x99, 0x00, 0x01},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			captureDryRun(t, func() error { return runSetCommand(tt.args, testProperties()) }, tt.packet)
		})
	}
}

// Every property with named values in parseSetValue must exist in the real
// table, or `set <property> <name>` is rejected as an unknown property.
func TestRunSetCommandNamedValues(t *testing.T) {
	tests := []struct {
		property string
		value    string
		packet   []byte
	}{
		{property: "selected-input", value: "hdmi2", packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x2d, 0x00, 0x01}},
		{property: "colour-mode", value: "warm", packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x03, 0x00, 0x02}},
		{property: "counter", value: "on", packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x28, 0x00, 0x01}},
		{property: "refresh", value: "on", packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x22, 0x00, 0x01}},
		{property: "timer", value: "countdown", packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x23, 0x00, 0x02}},
		{property: "timer-pause", value: "resume", packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x27, 0x00, 0x01}},
		{property: "kvm-switch", value: "usb-c", packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x69, 0x00, 0x01}},
		{property: "crosshair", value: "off", packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x37, 0x00, 0x00}},
	}

	for _, tt := range tests {
		t.Run(tt.property+"_"+tt.value, func(t *testing.T) {
			captureDryRun(t, func() error {
				return runSetCommand([]string{"-n", tt.property, tt.value}, testProperties())
			}, tt.packet)
		})
	}
}

func TestWritePropertySendsWhenNotDryRun(t *testing.T) {
	previousSend := sendPropertyReport
	t.Cleanup(func() { sendPropertyReport = previousSend })
	var gotCode uint16
	var gotReport []byte
	sendPropertyReport = func(code uint16, report []byte) error {
		gotCode = code
		gotReport = append([]byte(nil), report...)
		return nil
	}

	if err := writeProperty(0xe02d, 3, false); err != nil {
		t.Fatal(err)
	}
	packet := []byte{0x51, 0x85, 0x03, 0xe0, 0x2d, 0x00, 0x03}
	if gotCode != 0xe02d || len(gotReport) != 193 {
		t.Fatalf("send got code %#x, report length %d", gotCode, len(gotReport))
	}
	if !bytes.Equal(gotReport[0x41:0x41+len(packet)], packet) {
		t.Errorf("sent packet = % x, want % x", gotReport[0x41:0x41+len(packet)], packet)
	}
}

func TestWritePropertyPropagatesSendError(t *testing.T) {
	previousSend := sendPropertyReport
	t.Cleanup(func() { sendPropertyReport = previousSend })
	want := errors.New("send failed")
	sendPropertyReport = func(uint16, []byte) error { return want }
	if err := writeProperty(0x10, 50, false); !errors.Is(err, want) {
		t.Errorf("writeProperty() error = %v, want %v", err, want)
	}
}

func TestRunSetCommandRejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing value", args: []string{"brightness"}, want: "usage:"},
		{name: "unknown property", args: []string{"unknown", "1"}, want: "unknown property"},
		{name: "known code out of range", args: []string{"0x10", "101"}, want: "outside the allowed range"},
		{name: "invalid property code", args: []string{"0", "1"}, want: "property code 0 is invalid"},
		{name: "named value out of range", args: []string{"colour-mode", "4"}, want: "outside the allowed range"},
		{name: "named value for unknown code", args: []string{"0x99=warm"}, want: `invalid value "warm" for 0x99`},
		{name: "empty value", args: []string{"brightness="}, want: `invalid value "" for brightness`},
		// Go's flag package stops at the first argument, so -n must come first.
		{name: "flag after arguments", args: []string{"brightness", "50", "-n"}, want: "usage:"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			failOnSend(t)
			err := runSetCommand(tt.args, testProperties())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("runSetCommand() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

func TestSetFromFlagsDryRun(t *testing.T) {
	tests := []struct {
		name    string
		prop    string
		propNum uint
		value   int
		input   string
		packet  []byte
	}{
		{
			name:   "property name",
			prop:   "brightness",
			value:  50,
			packet: []byte{0x51, 0x84, 0x03, 0x10, 0x00, 0x32},
		},
		{
			name:    "property number bypasses known range",
			propNum: 0x10,
			value:   101,
			packet:  []byte{0x51, 0x84, 0x03, 0x10, 0x00, 0x65},
		},
		{
			name:   "input name",
			input:  "displayport",
			value:  -1,
			packet: []byte{0x51, 0x85, 0x03, 0xe0, 0x2d, 0x00, 0x02},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			captureDryRun(t, func() error {
				return setFromFlags(tt.prop, tt.propNum, tt.value, tt.input, true, testProperties())
			}, tt.packet)
		})
	}
}

func TestSetFromFlagsRejectsInvalidArguments(t *testing.T) {
	tests := []struct {
		name    string
		prop    string
		propNum uint
		value   int
		input   string
		want    string
	}{
		{name: "both property selectors", prop: "brightness", propNum: 0x10, value: 50, want: "specify only one"},
		{name: "input with value", input: "hdmi1", value: 1, want: "specify -input by itself"},
		{name: "missing value", prop: "brightness", value: -1, want: "-val is required"},
		{name: "unknown property", prop: "unknown", value: 1, want: "unknown property: unknown"},
		{name: "named property out of range", prop: "brightness", value: 101, want: "outside the allowed range"},
		{name: "no property", value: 1, want: "-input, -prop, -propNum, or `set` is required"},
		{name: "property number value too large", propNum: 0x10, value: 0x10000, want: "outside the range 0-65535"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			failOnSend(t)
			err := setFromFlags(tt.prop, tt.propNum, tt.value, tt.input, false, testProperties())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("setFromFlags() error = %v, want text %q", err, tt.want)
			}
		})
	}
}

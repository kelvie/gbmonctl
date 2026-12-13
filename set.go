package main

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"strconv"
	"strings"

	"github.com/sstallion/go-hid"
)

// selectedInputCode is Gigabyte's vendor-specific source selector, read by
// OSD Sidekick as GetOSD(2, {0xe0, 0x2d, 0}). Values 0, 1, and 2 select HDMI 1,
// HDMI 2, and DisplayPort. A related Gigabyte reference assigns 3 to USB-C;
// that mapping has not yet been verified on this M32Q. Unlike VCP 0x60, this
// reports the selected connector even when it has no signal.
const (
	selectedInputCode uint16 = 0xe02d
	monitorVendorID          = 0x0bda
	monitorProductID         = 0x1100
)

func parseInputName(input string) (uint16, error) {
	name := strings.ToLower(strings.NewReplacer("-", "", "_", "", " ", "").Replace(input))
	switch name {
	case "hdmi1":
		return 0, nil
	case "hdmi2":
		return 1, nil
	case "dp", "displayport":
		return 2, nil
	case "usbc", "typec":
		return 3, nil
	default:
		return 0, fmt.Errorf("unknown input %q (choose hdmi1, hdmi2, displayport, or usb-c)", input)
	}
}

// runSetCommand handles the shorter `gbmonctl set <property> <value>` form.
// It also accepts `gbmonctl set <property>=<value>` and `-n` for dry runs.
func runSetCommand(args []string, properties map[string]Property) error {
	flags := flag.NewFlagSet("set", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dryRun := flags.Bool("n", false, "Print the command without sending it")
	if err := flags.Parse(args); err != nil {
		return err
	}
	args = flags.Args()

	if len(args) == 1 {
		parts := strings.SplitN(args[0], "=", 2)
		if len(parts) == 2 {
			args = parts
		}
	}
	if len(args) != 2 {
		return errors.New("usage: gbmonctl set [-n] <property> <value> (example: set brightness 50)")
	}

	name := strings.ToLower(args[0])
	if name == "input" {
		name = "selected-input"
	}

	var code uint16
	var property Property
	knownProperty := false
	if p, ok := properties[name]; ok {
		code, property, knownProperty = p.Value, p, true
	} else if parsed, err := strconv.ParseUint(name, 0, 16); err == nil {
		code = uint16(parsed)
		if p, ok := propertyByCode(properties, code); ok {
			property, knownProperty = p, true
			name = p.Name
		}
	} else {
		return fmt.Errorf("unknown property %q (use `gbmonctl -help` to list properties)", args[0])
	}
	if code == 0 {
		return errors.New("property code 0 is invalid")
	}

	value, err := parseSetValue(name, args[1])
	if err != nil {
		return err
	}
	if knownProperty && (value < property.Min || value > property.Max) {
		return fmt.Errorf("value %d for %s is outside the allowed range %d-%d", value, property.Name, property.Min, property.Max)
	}
	return writeProperty(code, value, *dryRun)
}

func propertyByCode(properties map[string]Property, code uint16) (Property, bool) {
	for _, p := range properties {
		if p.Value == code {
			return p, true
		}
	}
	return Property{}, false
}

func parseSetValue(name, text string) (uint16, error) {
	switch name {
	case "input", "selected-input":
		return parseInputName(text)
	case "colour-mode":
		switch strings.ToLower(text) {
		case "cool":
			return 0, nil
		case "normal":
			return 1, nil
		case "warm":
			return 2, nil
		case "user", "user-defined":
			return 3, nil
		}
	case "counter", "refresh":
		switch strings.ToLower(text) {
		case "off":
			return 0, nil
		case "on":
			return 1, nil
		}
	case "timer":
		switch strings.ToLower(text) {
		case "off":
			return 0, nil
		case "up", "countup":
			return 1, nil
		case "down", "countdown":
			return 2, nil
		}
	case "timer-pause":
		switch strings.ToLower(text) {
		case "pause":
			return 0, nil
		case "resume":
			return 1, nil
		}
	case "kvm-switch":
		switch strings.ToLower(text) {
		case "device0", "usb-b":
			return 0, nil
		case "device1", "usb-c":
			return 1, nil
		}
	case "crosshair":
		if strings.EqualFold(text, "off") {
			return 0, nil
		}
	}

	value, err := strconv.ParseInt(text, 0, 32)
	if err != nil || value < 0 || value > 0xffff {
		return 0, fmt.Errorf("invalid value %q for %s", text, name)
	}
	return uint16(value), nil
}

// setFromFlags preserves the original -prop/-val and -propNum interfaces.
func setFromFlags(prop string, propNum uint, value int, input string, dryRun bool, properties map[string]Property) error {
	if input != "" {
		if prop != "" || propNum != 0 || value != -1 {
			return errors.New("specify -input by itself")
		}
		inputValue, err := parseInputName(input)
		if err != nil {
			return err
		}
		return writeProperty(selectedInputCode, inputValue, dryRun)
	}

	if prop == "" && propNum == 0 {
		return errors.New("-input, -prop, -propNum, or `set` is required")
	}
	if value == -1 {
		return errors.New("-val is required")
	}
	if prop != "" && propNum != 0 {
		return errors.New("specify only one of -prop or -propNum")
	}

	var code uint16
	if propNum != 0 {
		code = uint16(propNum)
	} else {
		p, ok := properties[prop]
		if !ok {
			return fmt.Errorf("unknown property: %s", prop)
		}
		if value < int(p.Min) || value > int(p.Max) {
			return fmt.Errorf("value %d for property %s is outside the allowed range %d-%d", value, p.Name, p.Min, p.Max)
		}
		code = p.Value
	}
	if value < 0 || value > 0xffff {
		return fmt.Errorf("value %d is outside the range 0-65535", value)
	}
	return writeProperty(code, uint16(value), dryRun)
}

func writeProperty(code, value uint16, dryRun bool) error {
	// HID reports are 192 bytes plus the leading report ID byte.
	buf := make([]byte, 193)
	copy(buf[1:], []byte{0x40, 0xc6})
	copy(buf[1+6:], []byte{0x20, 0, 0x6e, 0, 0x80})

	msg := make([]byte, 0, 4)
	if code > 0xff {
		msg = binary.BigEndian.AppendUint16(msg, code)
	} else {
		msg = append(msg, byte(code))
	}
	msg = binary.BigEndian.AppendUint16(msg, value)
	packet := append([]byte{0x51, byte(0x81 + len(msg)), 0x03}, msg...)
	copy(buf[1+0x40:], packet)

	if dryRun {
		log.Println("Would have sent:\n" + hex.Dump(buf))
		return nil
	}

	if err := sendPropertyReport(code, buf); err != nil {
		return err
	}
	log.Printf("Property %#x set to %d.", code, value)
	return nil
}

var sendPropertyReport = func(code uint16, buf []byte) error {
	if err := hid.Init(); err != nil {
		return fmt.Errorf("initialize HID: %w", err)
	}
	defer hid.Exit()

	dev, err := hid.OpenFirst(monitorVendorID, monitorProductID)
	if err != nil {
		return fmt.Errorf("open monitor HID device: %w", err)
	}
	defer dev.Close()

	if _, err := dev.Write(buf); err != nil {
		return fmt.Errorf("send property %#x: %w", code, err)
	}
	return nil
}

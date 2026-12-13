package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
)

type Property struct {
	Name        string
	Description string
	Min         uint16
	Max         uint16
	Value       uint16
}

func defaultProperties() []Property {
	return []Property{
		{
			Name:  "brightness",
			Min:   0,
			Max:   100,
			Value: 0x10,
		},
		{
			Name:  "contrast",
			Min:   0,
			Max:   100,
			Value: 0x12,
		},
		{
			Name:  "sharpness",
			Min:   0,
			Max:   10,
			Value: 0x87,
		},
		{
			Name:  "volume",
			Min:   0,
			Max:   100,
			Value: 0x62,
		},
		{
			Name:        "low-blue-light",
			Description: "Blue light reduction. 0 means no reduction.",
			Min:         0,
			Max:         10,
			Value:       0xe00b,
		},
		{
			Name:        "selected-input",
			Description: "Gigabyte source selector: 0 HDMI 1, 1 HDMI 2, 2 DisplayPort, 3 USB-C (not verified on M32Q)",
			Min:         0,
			Max:         3,
			Value:       selectedInputCode,
		},
		{
			Name:        "kvm-switch",
			Description: "Switch KVM to device 0 or 1",
			Min:         0,
			Max:         1,
			Value:       0xe069,
		},
		{
			Name:        "colour-mode",
			Description: "0 is cool, 1 is normal, 2 is warm, 3 is user-defined.",
			Min:         0,
			Max:         3,
			Value:       0xe003,
		},
		{
			Name:        "count",
			Description: "Set counter to specific value",
			Min:         0,
			Max:         99,
			Value:       0xe02a,
		},
		{
			Name:        "counter",
			Description: "1 to show gaming counter on screen, 0 to hide it",
			Min:         0,
			Max:         1,
			Value:       0xe028,
		},
		{
			Name:        "crosshair",
			Description: "0 is off, 1-4 switches between crosshairs",
			Min:         0,
			Max:         4,
			Value:       0xe037,
		},
		{
			Name:        "refresh",
			Description: "0 is off, 1 shows refresh rate on screen",
			Min:         0,
			Max:         1,
			Value:       0xe022,
		},
		{
			Name:        "rgb-red",
			Description: "Red value -- only works if colour-mode is set to 3",
			Min:         0,
			Max:         100,
			Value:       0xe004,
		},
		{
			Name:        "rgb-green",
			Description: "Green value -- only works if colour-mode is set to 3",
			Min:         0,
			Max:         100,
			Value:       0xe005,
		},
		{
			Name:        "rgb-blue",
			Description: "Blue value -- only works if colour-mode is set to 3",
			Min:         0,
			Max:         100,
			Value:       0xe006,
		},
		{
			Name:        "timer",
			Description: "0 is off, 1 starts the timer, 2 starts countdown",
			Min:         0,
			Max:         2,
			Value:       0xe023,
		},
		{
			Name:        "timer-location",
			Description: "1st byte can be 0 (left) or 1 (right), 2nd -- 0 (top), 1 (center) or 2 (bottom)",
			Min:         0x0000,
			Max:         0x0102,
			Value:       0xe02b,
		},
		{
			Name:        "timer-pause",
			Description: "0 is pause, 1 resume",
			Min:         0,
			Max:         1,
			Value:       0xe027,
		},
		{
			Name:        "timer-set",
			Description: "First byte - minutes, 2nd byte - seconds",
			Min:         0,
			Max:         0x633c,
			Value:       0xe026,
		},
	}
}

func main() {
	properties := defaultProperties()
	propMap := make(map[string]Property)
	propHelp := []string{}
	for _, p := range properties {
		propMap[p.Name] = p
		propText := fmt.Sprintf("\t%s (%d-%d)", p.Name, p.Min, p.Max)
		if p.Description != "" {
			propText = propText + "\n\t\t" + p.Description
		}
		propHelp = append(propHelp, propText)
	}
	if len(os.Args) > 1 && strings.EqualFold(os.Args[1], "set") {
		if err := runSetCommand(os.Args[2:], propMap); err != nil {
			fmt.Fprintln(os.Stderr, "ERROR:", err)
			os.Exit(2)
		}
		return
	}

	prop := flag.String("prop", "", "Property to set. Available properties: \n"+strings.Join(propHelp, "\n"))
	propNum := flag.Uint("propNum", 0, "Property number to set instead of -prop")
	val := flag.Int("val", -1, "Value to set property to")
	input := flag.String("input", "", "Switch input by name: hdmi1, hdmi2, displayport, or usb-c")
	dryrun := flag.Bool("n", false, "Dry run: test commands and print instead")

	log.SetFlags(log.LstdFlags | log.Lshortfile)
	flag.Parse()

	errExit := func(str string) {
		fmt.Printf("ERROR: %s\n\n", str)
		flag.Usage()
		os.Exit(1)
	}

	if err := setFromFlags(*prop, *propNum, *val, *input, *dryrun, propMap); err != nil {
		errExit(err.Error())
	}
}

package main

import "github.com/egoist/mygo"

// The title bar every GUI app shares (go-mygo-starter/specification/
// title-bar-requirements.md, TB-001..006).
const (
	headerHeight = 52 // H
	headerGap    = 12 // G, between the window controls and the content
	headerPad    = 16 // the app's own padding where no controls are
	// closeButtonHeight is AppKit's close button frame, measured on macOS 15.
	closeButtonHeight = 16
)

// trafficLights centers the macOS window controls in the header.
var trafficLights = &mygo.Point{X: 20, Y: (headerHeight - closeButtonHeight) / 2}

// headerSide is the padding on one side of the header: clear of the window
// controls when they are there, the app's own padding when not.
func headerSide(inset float32) float32 {
	if inset > 0 {
		return inset + headerGap
	}
	return headerPad
}

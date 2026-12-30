package main

import _ "embed"

// appIconName is the bundle's icon file, without its .icns extension.
const appIconName = "appicon"

// appIcon is built from assets/appicon.svg with `make icon`.
//
//go:embed assets/appicon.icns
var appIcon []byte

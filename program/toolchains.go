package program

import _ "embed"

// ToolchainsScript installs build tools, Python 3, Go and Node (program/toolchains.sh). The agent
// images run the same file; Kevaso VMs run it as an init step.
//
//go:embed toolchains.sh
var ToolchainsScript string

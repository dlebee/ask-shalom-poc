package kevasodef

// Where Ask Shalom's one Kevaso binary lives in a silo, and the names the controller and the
// target agree on.
const (
	// BinDir and BinPath: the controller-kevaso binary in every silo Ask Shalom makes. The same
	// binary is the controller, the session service stub and the exec relay.
	BinDir  = "/opt/ask-shalom"
	BinName = "controller-kevaso"
	BinPath = BinDir + "/" + BinName

	// ControllerSilo, ControllerAccount, ControllerRole: what InstallDefinition puts in
	// v1.SystemNamespace.
	ControllerSilo    = "controller"
	ControllerAccount = "askshalom-controller"
	ControllerRole    = "askshalom-controller"
	ControllerDaemon  = "controller"

	// SessionDaemon is the silo daemon that runs the agent's session service.
	SessionDaemon = "session"

	// AnnotationBinary on a silo: the sha256 of the binary last uploaded into it.
	AnnotationBinary = "askshalom.ai/binary-sha256"
)

// WaitAndRun is a daemon script that waits for the binary to be uploaded, then runs it with args.
// It ends when the binary does, so the daemon's restart brings it back (and picks up a new upload).
func WaitAndRun(args string) string {
	return "while [ ! -x " + BinPath + " ]; do sleep 1; done; exec " + BinPath + " " + args
}

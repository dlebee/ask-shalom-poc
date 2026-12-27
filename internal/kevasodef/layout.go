package kevasodef

import "strconv"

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

// Delivery of the binary into agent silos. A silo can't exec into another (Kevaso's in-silo API
// endpoint passes no streams), so the controller pushes: the agent silo opens BootPort to the
// controller silo only (allowFrom), a one-shot receiver there takes the binary, checks it against
// the sha256 pinned in the silo's spec, and installs it. NOTES-kevaso.md.
const (
	BootPort     = 7719
	BootPortName = "askshalom-boot"
	// DistDir in the controller silo holds the builds for each arch (controller-kevaso-linux-ARCH).
	DistDir = BinDir + "/dist"
)

// DistName is the build for a Go arch.
func DistName(arch string) string { return BinName + "-linux-" + arch }

// GoArch maps uname -m to a Go arch.
func GoArch(machine string) string {
	switch machine {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	}
	return machine
}

// bootReceiver is the one-shot receiver: GET answers the machine, PUT installs the binary when
// its sha256 is the expected one, then it ends.
const bootReceiver = `import hashlib,http.server,os,platform,sys
host,port,want,dst=sys.argv[1],int(sys.argv[2]),sys.argv[3],sys.argv[4]
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(s):
        b=platform.machine().encode()
        s.send_response(200); s.send_header("Content-Length",str(len(b))); s.end_headers(); s.wfile.write(b)
    def do_PUT(s):
        d=s.rfile.read(int(s.headers.get("Content-Length","0")))
        if hashlib.sha256(d).hexdigest()!=want:
            s.send_response(400); s.send_header("Content-Length","0"); s.end_headers(); return
        open(dst+".new","wb").write(d); os.chmod(dst+".new",0o755); os.replace(dst+".new",dst)
        s.send_response(204); s.end_headers(); s.server.done=True
    def log_message(s,*a): pass
srv=http.server.HTTPServer((host,port),H); srv.done=False
while not srv.done: srv.handle_request()
`

// BootAndRun is a daemon script: unless the binary with the pinned sha256 for this machine is
// there, receive it; then run it with args. sha maps Go arch to sha256.
func BootAndRun(sha map[string]string, args string) string {
	return "B=" + BinPath + "\n" +
		"case $(uname -m) in x86_64) S=" + sha["amd64"] + ";; aarch64|arm64) S=" + sha["arm64"] + ";; *) echo unsupported machine; exit 1;; esac\n" +
		"if ! echo \"$S  $B\" | sha256sum -c --status 2>/dev/null; then\n" +
		"  mkdir -p " + BinDir + "\n" +
		"  python3 -c '" + bootReceiver + "' 0.0.0.0 " + strconv.Itoa(BootPort) + " \"$S\" \"$B\" || exit 1\n" +
		"fi\n" +
		"exec $B " + args + "\n"
}

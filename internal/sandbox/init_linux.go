//go:build linux

package sandbox

// The box's init and its client. Both are this program, run again with a
// flag (initFlag in the box, runFlag on the host), which the package's init
// function recognises before anything else runs: so nodwyn's binary and a
// test binary alike can be both.
//
// The init listens on a Unix socket in the folder the host shares with the
// box. A client sends one request, a line of JSON, with its standard input,
// output and error attached (SCM_RIGHTS); the init starts the program in a
// session of its own with those, answers with its pid, passes on the
// signals the client relays, and when the program ends stops what it left
// in its process group and answers with how it ended. A client that goes
// away (killed) takes its program's process group with it.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	initFlag = "-nodwyn-box-init"
	runFlag  = "-nodwyn-box-run"
)

// request is what the init is asked: run a program, list the box's
// processes, or connect to a port on its loopback.
type request struct {
	Op   string   `json:"op"`
	Argv []string `json:"argv,omitempty"`
	Env  []string `json:"env,omitempty"`
	Dir  string   `json:"dir,omitempty"`
	// TTY asks for a terminal of the box's own, of Rows and Cols, for the
	// program: its master comes back with the reply, and the client relays
	// between it and its own terminal. A terminal of the host's is not in
	// the box's /dev/pts, so a program could not name it (tmux could not
	// find its tty).
	TTY        bool `json:"tty,omitempty"`
	Rows, Cols int  `json:",omitempty"`
	Port       int  `json:"port,omitempty"`
	PID        int  `json:"pid,omitempty"`
}

// reply is one line of the init's answers.
type reply struct {
	Error     string    `json:"error,omitempty"`
	NotFound  bool      `json:"not_found,omitempty"`
	PID       int       `json:"pid,omitempty"`
	Exited    bool      `json:"exited,omitempty"`
	Code      int       `json:"code,omitempty"`
	Signal    int       `json:"signal,omitempty"`
	Processes []Process `json:"processes,omitempty"`
}

// message is what a client sends after its request: a signal to pass on.
type message struct {
	Signal int `json:"signal"`
}

func init() {
	if len(os.Args) == 2 && os.Args[1] == setupFlag {
		os.Exit(runSetup())
	}
	if len(os.Args) > 2 {
		switch os.Args[1] {
		case initFlag:
			os.Exit(runInit(os.Args[2]))
		case runFlag:
			os.Exit(runClient(os.Args[2], os.Args[3:]))
		}
	}
}

// lookPathIn finds a program on the PATH env names.
func lookPathIn(name string, env []string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	path := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			path = kv[len("PATH="):]
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

// runInit is the box's init: it forwards the proxy port and serves
// requests until the box ends.
func runInit(io string) int {
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE)
	if _, err := os.Stat(filepath.Join(io, "proxy.sock")); err == nil {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", boxProxyPort))
		if err != nil {
			fmt.Fprintln(os.Stderr, "box init:", err)
			return 1
		}
		go forward(l, filepath.Join(io, "proxy.sock"))
	}
	ctl := filepath.Join(io, "ctl.sock")
	_ = os.Remove(ctl)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: ctl, Net: "unix"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "box init:", err)
		return 1
	}
	for {
		conn, err := l.AcceptUnix()
		if err != nil {
			return 1
		}
		go serve(conn)
	}
}

// forward carries the box's connections to the proxy port on to the
// proxy's socket on the host.
func forward(l net.Listener, sock string) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			up, err := net.Dial("unix", sock)
			if err != nil {
				c.Close()
				return
			}
			splice(c, up)
		}()
	}
}

func splice(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
	a.Close()
	b.Close()
}

func send(w io.Writer, r reply) {
	raw, _ := json.Marshal(r)
	_, _ = w.Write(append(raw, '\n'))
}

// serve answers one connection.
func serve(conn *net.UnixConn) {
	defer conn.Close()
	// The request is read with its descriptors, one byte at a time past
	// the first read, so nothing after its line is taken.
	buf := make([]byte, 64<<10)
	oob := make([]byte, unix.CmsgSpace(3*4))
	n, oobn, _, _, err := conn.ReadMsgUnix(buf, oob)
	if err != nil {
		return
	}
	var fds []int
	if msgs, err := unix.ParseSocketControlMessage(oob[:oobn]); err == nil {
		for _, m := range msgs {
			if rights, err := unix.ParseUnixRights(&m); err == nil {
				fds = append(fds, rights...)
			}
		}
	}
	files := make([]*os.File, len(fds))
	for i, fd := range fds {
		files[i] = os.NewFile(uintptr(fd), "fd"+strconv.Itoa(i))
	}
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	line := buf[:n]
	for !strings.Contains(string(line), "\n") {
		one := make([]byte, 1)
		if _, err := conn.Read(one); err != nil {
			return
		}
		line = append(line, one[0])
	}
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		send(conn, reply{Error: "a request the box's init does not read"})
		return
	}
	switch req.Op {
	case "ps":
		procs, err := listProcesses()
		if err != nil {
			send(conn, reply{Error: err.Error()})
			return
		}
		send(conn, reply{Processes: procs})
	case "stop":
		if req.PID <= 1 || req.PID == os.Getpid() || syscall.Kill(req.PID, 0) != nil {
			send(conn, reply{Error: fmt.Sprintf("no process %d in the work box", req.PID)})
			return
		}
		_ = syscall.Kill(req.PID, syscall.SIGTERM)
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if syscall.Kill(req.PID, 0) != nil || zombie(req.PID) {
				send(conn, reply{})
				return
			}
		}
		_ = syscall.Kill(req.PID, syscall.SIGKILL)
		send(conn, reply{})
	case "dial":
		up, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(req.Port)), 10*time.Second)
		if err != nil {
			send(conn, reply{Error: fmt.Sprintf("nothing in the task's work box listens on port %d", req.Port)})
			return
		}
		send(conn, reply{})
		splice(conn, up)
	case "run":
		if len(files) != 3 {
			send(conn, reply{Error: "a program needs its standard input, output and error"})
			return
		}
		run(conn, req, files)
	default:
		send(conn, reply{Error: "no such request: " + req.Op})
	}
}

// run starts a program for a client and reports how it ends.
func run(conn *net.UnixConn, req request, files []*os.File) {
	if len(req.Argv) == 0 {
		send(conn, reply{Error: "no program"})
		return
	}
	path, err := lookPathIn(req.Argv[0], req.Env)
	if err != nil {
		send(conn, reply{Error: err.Error(), NotFound: true})
		return
	}
	cmd := exec.Command(path)
	cmd.Args = req.Argv
	cmd.Env = req.Env
	cmd.Dir = req.Dir
	if _, err := os.Stat(req.Dir); err != nil {
		// The client's folder is not in the box: a caller that named none.
		cmd.Dir = "/"
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = files[0], files[1], files[2]
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	var master *os.File
	if req.TTY {
		var slave *os.File
		var err error
		master, slave, err = openPTY(req.Rows, req.Cols)
		if err != nil {
			send(conn, reply{Error: "a terminal in the box: " + err.Error()})
			return
		}
		defer master.Close()
		defer slave.Close()
		cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
		cmd.SysProcAttr.Setctty, cmd.SysProcAttr.Ctty = true, 0
	}
	if err := cmd.Start(); err != nil {
		send(conn, reply{Error: err.Error()})
		return
	}
	pgid := cmd.Process.Pid
	if c, ok := cmd.Stdin.(*os.File); ok && master != nil {
		c.Close() // the program's own; its output ends when the program's does
	}
	if master != nil {
		raw, _ := json.Marshal(reply{PID: pgid})
		if _, _, err := conn.WriteMsgUnix(append(raw, '\n'), unix.UnixRights(int(master.Fd())), nil); err != nil {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			_ = cmd.Wait()
			return
		}
		master.Close()
	} else {
		send(conn, reply{PID: pgid})
	}
	for _, f := range files {
		f.Close() // the program has them; the client's own go when it does
	}
	// Signals from the client, until it goes; a client that went away
	// takes the program with it.
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		dec := json.NewDecoder(conn)
		for {
			var m message
			if err := dec.Decode(&m); err != nil {
				return
			}
			if m.Signal > 0 {
				_ = syscall.Kill(-pgid, syscall.Signal(m.Signal))
			}
		}
	}()
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	var werr error
	select {
	case werr = <-waited:
	case <-gone:
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		<-waited
		return
	}
	// What the program left in its process group is stopped, as a
	// command's leftovers are outside a box (prim's runStopping).
	stopGroup(pgid)
	r := reply{Exited: true}
	var exit *exec.ExitError
	if errors.As(werr, &exit) {
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			r.Signal = int(ws.Signal())
		} else {
			r.Code = exit.ExitCode()
		}
	} else if werr != nil {
		r.Code = 1
	}
	send(conn, r)
}

// openPTY opens a terminal in the box's own /dev/pts.
func openPTY(rows, cols int) (master, slave *os.File, err error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	if err := unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		m.Close()
		return nil, nil, err
	}
	n, err := unix.IoctlGetUint32(int(m.Fd()), unix.TIOCGPTN)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	sl, err := os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	if rows > 0 && cols > 0 {
		_ = unix.IoctlSetWinsize(int(m.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)})
	}
	return m, sl, nil
}

// stopGroup ends a process group: SIGTERM, then SIGKILL after two seconds.
func stopGroup(pgid int) {
	if syscall.Kill(-pgid, syscall.SIGTERM) != nil {
		return
	}
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if syscall.Kill(-pgid, 0) != nil {
			return
		}
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

// zombie is whether a process has ended and waits for its parent.
func zombie(pid int) bool {
	stat, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return true
	}
	s := string(stat)
	fields := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	return len(fields) > 0 && fields[0] == "Z"
}

// listProcesses lists the box's processes but the two that make it.
func listProcesses() ([]Process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	self := os.Getpid()
	var out []Process
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == 1 || pid == self {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", e.Name(), "stat"))
		if err != nil {
			continue
		}
		// pid (comm) state ppid ...: comm may hold spaces and parentheses.
		s := string(stat)
		i := strings.LastIndexByte(s, ')')
		fields := strings.Fields(s[i+1:])
		ppid := 0
		if len(fields) > 1 {
			ppid, _ = strconv.Atoi(fields[1])
		}
		cmdline, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		line := strings.TrimSpace(strings.ReplaceAll(string(cmdline), "\x00", " "))
		if line == "" {
			line = "[" + s[strings.IndexByte(s, '(')+1:i] + "]"
		}
		out = append(out, Process{PID: pid, PPID: ppid, Command: cut(line)})
	}
	return out, nil
}

func cut(s string) string {
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

// relayed are the signals a client passes on to its program.
var relayed = []os.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGUSR1, syscall.SIGUSR2, syscall.SIGCONT, syscall.SIGTSTP}

// runClient runs argv (after "--") in the box whose init listens on ctl,
// and exits as it does.
func runClient(ctl string, args []string) int {
	if len(args) < 2 || args[0] != "--" {
		fmt.Fprintln(os.Stderr, "nodwyn box: no program")
		return 2
	}
	argv := args[1:]
	signal.Ignore(syscall.SIGPIPE)
	// A program whose standard input is a terminal (term-open's) gets a
	// terminal of the box's own, which this client relays to and from its
	// own in raw mode, passing on its size when it changes.
	tty := false
	var size *unix.Winsize
	if ws, err := unix.IoctlGetWinsize(0, unix.TIOCGWINSZ); err == nil {
		tty, size = true, ws
	}
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: ctl, Net: "unix"})
	if err != nil {
		fmt.Fprintln(os.Stderr, "nodwyn box: the session's work box is gone:", err)
		return 126
	}
	dir, _ := os.Getwd()
	req := request{Op: "run", Argv: argv, Env: os.Environ(), Dir: dir, TTY: tty}
	if size != nil {
		req.Rows, req.Cols = int(size.Row), int(size.Col)
	}
	raw, _ := json.Marshal(req)
	if _, _, err := conn.WriteMsgUnix(append(raw, '\n'), unix.UnixRights(0, 1, 2), nil); err != nil {
		fmt.Fprintln(os.Stderr, "nodwyn box:", err)
		return 126
	}
	// The first reply, which may carry the terminal's master.
	buf := make([]byte, 4096)
	oob := make([]byte, unix.CmsgSpace(4))
	n, oobn, _, _, err := conn.ReadMsgUnix(buf, oob)
	if err != nil || n == 0 {
		fmt.Fprintln(os.Stderr, "nodwyn box: the session's work box ended")
		return 126
	}
	var master *os.File
	if msgs, err := unix.ParseSocketControlMessage(oob[:oobn]); err == nil {
		for _, m := range msgs {
			if fds, err := unix.ParseUnixRights(&m); err == nil && len(fds) == 1 {
				master = os.NewFile(uintptr(fds[0]), "pty")
			}
		}
	}
	first := buf[:n]
	sigs := make(chan os.Signal, 8)
	signal.Notify(sigs, relayed...)
	go func() {
		for sig := range sigs {
			raw, _ := json.Marshal(message{Signal: int(sig.(syscall.Signal))})
			_, _ = conn.Write(append(raw, '\n'))
		}
	}()
	drained := make(chan struct{})
	if master != nil {
		drained = relay(master)
	} else {
		close(drained)
	}
	dec := json.NewDecoder(io.MultiReader(bytes.NewReader(first), bufio.NewReader(conn)))
	for {
		var r reply
		if err := dec.Decode(&r); err != nil {
			fmt.Fprintln(os.Stderr, "nodwyn box: the session's work box ended")
			return 128 + int(syscall.SIGKILL)
		}
		if r.Exited {
			select {
			case <-drained:
			case <-time.After(time.Second):
			}
		}
		switch {
		case r.Error != "":
			fmt.Fprintf(os.Stderr, "nodwyn box: %s: %s\n", argv[0], r.Error)
			if r.NotFound {
				return 127
			}
			return 126
		case r.Exited && r.Signal > 0:
			// Ended by the same signal, so whoever waits for the client
			// reads what ended the program.
			signal.Reset()
			sig := syscall.Signal(r.Signal)
			_ = syscall.Kill(os.Getpid(), sig)
			time.Sleep(100 * time.Millisecond)
			return 128 + r.Signal
		case r.Exited:
			return r.Code
		}
	}
}

// relay carries bytes between this client's terminal, put in raw mode, and
// the box's terminal master, and passes on a change of size. The channel
// it returns closes when the program's output has all been read.
func relay(master *os.File) chan struct{} {
	if t, err := unix.IoctlGetTermios(0, unix.TCGETS); err == nil {
		raw := *t
		raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
		raw.Oflag &^= unix.OPOST
		raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
		raw.Cflag &^= unix.CSIZE | unix.PARENB
		raw.Cflag |= unix.CS8
		raw.Cc[unix.VMIN], raw.Cc[unix.VTIME] = 1, 0
		_ = unix.IoctlSetTermios(0, unix.TCSETS, &raw)
	}
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	go func() {
		for range winch {
			if ws, err := unix.IoctlGetWinsize(0, unix.TIOCGWINSZ); err == nil {
				_ = unix.IoctlSetWinsize(int(master.Fd()), unix.TIOCSWINSZ, ws)
			}
		}
	}()
	go func() { _, _ = io.Copy(master, os.Stdin) }()
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(os.Stdout, master)
		close(done)
	}()
	return done
}

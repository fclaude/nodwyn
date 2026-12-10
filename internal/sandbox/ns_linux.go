//go:build linux

package sandbox

// nodwyn's own namespaces (ADR 65, amended 2026-12-10): what bubblewrap did
// for the box, done by this program, run again with setupFlag in user,
// mount, PID, IPC and UTS namespaces of its own (and a network namespace,
// for the work box). As root of its user namespace, with the capabilities
// Go hands across exec as ambient ones, it builds the box's root: the
// system bound read-only, a /proc, /dev/pts and /dev/shm of its own, the
// plan's mounts over them; pivots into it; brings up loopback; refuses
// further user namespaces; drops every capability; and starts the box's
// first program, staying on as the PID namespace's init, which reaps what
// is left behind. The person's uid is the box's: the namespace maps it to
// itself, so files the box writes are the person's.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	setupFlag = "-nodwyn-box-setup"
	planEnv   = "NODWYN_BOX_PLAN"
)

// mountStep is one mount over the read-only system: a tmpfs at Dst, or Src
// bound at Dst, read and written ("bind") or read-only ("ro-bind"). Try
// skips a Src that does not exist.
type mountStep struct {
	Kind     string
	Src, Dst string
	Try      bool
}

// nsPlan is what the setup makes and then runs.
type nsPlan struct {
	Base     string // a host directory the new root is built in
	Steps    []mountStep
	Net      bool // a network namespace of its own, with loopback up
	NoUserns bool // nothing in the box makes another user namespace
	Env      []string
	Argv     []string
	Dir      string // the program's working directory, "/" when unset
}

// setupCommand is the command that makes a box from plan.
func setupCommand(self string, plan nsPlan) *exec.Cmd {
	raw, _ := json.Marshal(plan)
	cmd := exec.Command(self, setupFlag)
	cmd.Env = []string{planEnv + "=" + string(raw)}
	flags := uintptr(syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS | syscall.CLONE_NEWPID | syscall.CLONE_NEWIPC | syscall.CLONE_NEWUTS)
	if plan.Net {
		flags |= syscall.CLONE_NEWNET
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:                 flags,
		UidMappings:                []syscall.SysProcIDMap{{ContainerID: os.Getuid(), HostID: os.Getuid(), Size: 1}},
		GidMappings:                []syscall.SysProcIDMap{{ContainerID: os.Getgid(), HostID: os.Getgid(), Size: 1}},
		GidMappingsEnableSetgroups: false,
		// The person's uid is not root in the namespace, so exec would drop
		// the capabilities the setup needs: they cross it as ambient ones,
		// and the setup clears them before it starts anything.
		AmbientCaps: []uintptr{unix.CAP_SYS_ADMIN, unix.CAP_NET_ADMIN, unix.CAP_SYS_RESOURCE},
		Setpgid:     true,
		Pdeathsig:   syscall.SIGKILL,
	}
	return cmd
}

// runSetup is the setup: it makes the box and runs the plan's program in
// it, and exits as that program does.
func runSetup() int {
	var plan nsPlan
	if err := json.Unmarshal([]byte(os.Getenv(planEnv)), &plan); err != nil || len(plan.Argv) == 0 {
		fmt.Fprintln(os.Stderr, "nodwyn box: no plan")
		return 1
	}
	if err := makeRoot(plan); err != nil {
		fmt.Fprintln(os.Stderr, "nodwyn box:", err)
		return 1
	}
	path, err := lookPathIn(plan.Argv[0], plan.Env)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nodwyn box: %s: %v\n", plan.Argv[0], err)
		return 127
	}
	cmd := exec.Command(path)
	cmd.Args = plan.Argv
	cmd.Env = plan.Env
	cmd.Dir = plan.Dir
	if cmd.Dir == "" {
		cmd.Dir = "/"
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// A browser's DevTools pipe is its descriptors 3 and 4: they pass on.
	if _, err := unix.FcntlInt(3, unix.F_GETFD, 0); err == nil {
		if _, err := unix.FcntlInt(4, unix.F_GETFD, 0); err == nil {
			cmd.ExtraFiles = []*os.File{os.NewFile(3, "pipe-in"), os.NewFile(4, "pipe-out")}
		}
	}
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "nodwyn box:", err)
		return 126
	}
	child := cmd.Process.Pid
	go func() {
		for sig := range signals {
			_ = syscall.Kill(child, sig.(syscall.Signal))
		}
	}()
	// The PID namespace's init: it reaps whatever ends, the orphans of the
	// box's programs too, until its own program has.
	for {
		var ws unix.WaitStatus
		pid, err := unix.Wait4(-1, &ws, 0, nil)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return 1
		}
		if pid == child {
			if ws.Signaled() {
				return 128 + int(ws.Signal())
			}
			return ws.ExitStatus()
		}
	}
}

// makeRoot builds the box's root from plan, pivots into it, and gives up
// every capability.
func makeRoot(plan nsPlan) error {
	if err := unix.Mount("", "/", "", unix.MS_REC|unix.MS_PRIVATE, ""); err != nil {
		return fmt.Errorf("mount propagation: %w", err)
	}
	if err := unix.Mount("tmpfs", plan.Base, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=0755"); err != nil {
		return fmt.Errorf("the box's root: %w", err)
	}
	root := filepath.Join(plan.Base, "r")
	if err := os.Mkdir(root, 0o755); err != nil {
		return err
	}
	if err := bindAt("/", root, true); err != nil {
		return fmt.Errorf("the system: %w", err)
	}
	if err := unix.Mount("proc", root+"/proc", "proc", unix.MS_NOSUID|unix.MS_NODEV|unix.MS_NOEXEC, ""); err != nil {
		return fmt.Errorf("/proc: %w", err)
	}
	if err := unix.Mount("devpts", root+"/dev/pts", "devpts", unix.MS_NOSUID|unix.MS_NOEXEC, "newinstance,ptmxmode=0666,mode=620"); err != nil {
		return fmt.Errorf("/dev/pts: %w", err)
	}
	if err := unix.Mount(root+"/dev/pts/ptmx", root+"/dev/ptmx", "", unix.MS_BIND, ""); err != nil {
		return fmt.Errorf("/dev/ptmx: %w", err)
	}
	if err := unix.Mount("tmpfs", root+"/dev/shm", "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=1777"); err != nil {
		return fmt.Errorf("/dev/shm: %w", err)
	}
	for _, st := range plan.Steps {
		dst := filepath.Join(root, st.Dst)
		if st.Kind == "tmpfs" {
			if err := os.MkdirAll(dst, 0o755); err != nil && !st.Try {
				return fmt.Errorf("%s: %w", st.Dst, err)
			}
			if err := unix.Mount("tmpfs", dst, "tmpfs", unix.MS_NOSUID|unix.MS_NODEV, "mode=0755"); err != nil {
				return fmt.Errorf("tmpfs at %s: %w", st.Dst, err)
			}
			continue
		}
		info, err := os.Stat(st.Src)
		if err != nil {
			if st.Try {
				continue
			}
			return fmt.Errorf("%s: %w", st.Src, err)
		}
		if err := mountPoint(dst, info.IsDir()); err != nil {
			if st.Try {
				continue
			}
			return fmt.Errorf("%s: %w", st.Dst, err)
		}
		if err := bindAt(st.Src, dst, st.Kind == "ro-bind"); err != nil {
			return fmt.Errorf("%s at %s: %w", st.Src, st.Dst, err)
		}
	}
	if err := os.Chdir(root); err != nil {
		return err
	}
	// The old root is left under the new one and taken away at once:
	// pivot_root(".", ".") needs no folder in a root that is read-only.
	if err := unix.PivotRoot(".", "."); err != nil {
		return fmt.Errorf("pivot_root: %w", err)
	}
	if err := unix.Unmount(".", unix.MNT_DETACH); err != nil {
		return fmt.Errorf("the old root: %w", err)
	}
	if err := os.Chdir("/"); err != nil {
		return err
	}
	if plan.Net {
		if err := loopbackUp(); err != nil {
			return fmt.Errorf("loopback: %w", err)
		}
	}
	if plan.NoUserns {
		// Nothing in the box makes a user namespace of its own, in which it
		// would have the privileges to undo the box's mounts.
		if err := os.WriteFile("/proc/sys/user/max_user_namespaces", []byte("0"), 0); err != nil {
			return fmt.Errorf("refusing user namespaces: %w", err)
		}
	}
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	return unix.Prctl(unix.PR_CAP_AMBIENT, unix.PR_CAP_AMBIENT_CLEAR_ALL, 0, 0, 0)
}

// bindAt binds src at dst with everything mounted under it, read-only
// throughout when ro.
func bindAt(src, dst string, ro bool) error {
	if err := unix.Mount(src, dst, "", unix.MS_BIND|unix.MS_REC, ""); err != nil {
		return err
	}
	if !ro {
		return nil
	}
	attr := unix.MountAttr{Attr_set: unix.MOUNT_ATTR_RDONLY}
	return unix.MountSetattr(-1, dst, unix.AT_RECURSIVE, &attr)
}

// mountPoint makes sure dst exists as a folder or a file to bind onto: in a
// tmpfs of the box's it is made; on the read-only system it is already
// there, as the host has it.
func mountPoint(dst string, dir bool) error {
	if _, err := os.Lstat(dst); err == nil {
		return nil
	}
	if dir {
		return os.MkdirAll(dst, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// loopbackUp brings up the box's loopback.
func loopbackUp() error {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	ifr, err := unix.NewIfreq("lo")
	if err != nil {
		return err
	}
	if err := unix.IoctlIfreq(fd, unix.SIOCGIFFLAGS, ifr); err != nil {
		return err
	}
	ifr.SetUint16(ifr.Uint16() | unix.IFF_UP)
	return unix.IoctlIfreq(fd, unix.SIOCSIFFLAGS, ifr)
}

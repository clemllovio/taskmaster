package manager

import (
	"fmt"
	"sync"
	"syscall"
	"os"
	"os/exec"

	"taskmaster/config"
)

var umaskMutex sync.Mutex

func buildCmd(cfg config.ProgramConfig) (*exec.Cmd, error) {
	prog, args, err := splitCmd(cfg.Cmd)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(prog, args...)

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
	
	if cfg.WorkingDir != "" {
		cmd.Dir = cfg.WorkingDir
	}

	if len(cfg.Env) > 0 {
		cmd.Env = os.Environ()
		for k, v := range cfg.Env {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}

	return cmd, nil
}

func openLogFile(path string) (*os.File, error) {
	if path == "" {
		return nil, nil
	}
	return os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0666)
}

func closeLogFile(file *os.File) error {
	if file == nil {
		return nil
	}

	return file.Close()
}

func buildAndStartCmd(cfg config.ProgramConfig) (*exec.Cmd, error) {
	cmd, err := buildCmd(cfg)
	if err != nil {
		return nil, err
	}

	if cfg.Umask > 0o777 {
		return nil, fmt.Errorf("%w: %04o", errInvalidUmask, cfg.Umask)
	}

	umaskMutex.Lock()
	defer umaskMutex.Unlock()

	if cfg.Umask >= 0 {
		oldUmask := syscall.Umask(cfg.Umask)
		defer syscall.Umask(oldUmask)
	}

	stdout, err := openLogFile(cfg.StdoutLogfile)
	if err != nil {
		return nil, err
	}
	defer func() { _ = closeLogFile(stdout) }()

	stderr, err := openLogFile(cfg.StderrLogfile)
	if err != nil {
		return nil, err
	}
	defer func() { _ = closeLogFile(stderr) }()

	if stdout != nil {
		cmd.Stdout = stdout
	}
	if stderr != nil {
		cmd.Stderr = stderr
	}

	if err := cmd.Start(); err != nil {
		return nil, err
	}

	return cmd, nil
}
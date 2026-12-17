package logger

import (
	"fmt"
	"io"
	"sync"
	"time"
	"os"
	"strings"
)

type Level int

const (
	Debug Level = iota
	Info
	Warn
	Error
)

type Logger struct {
	mu sync.Mutex
	out io.Writer
	min Level
	now func() time.Time
	file *os.File
}

func (l Level) String() string {
	switch l {
		case Debug :
			return "DEBUG"
		case Info :
			return "INFO"
		case Warn :
			return "WARN"
		case Error :
			return "ERROR"
		default :
			return "UNKNOWN"
	}
}

func New(out io.Writer, min Level) *Logger {
	return &Logger{out: out, min: min, now: time.Now}
}

func (l *Logger) log(level Level, format string, args ...any) {
	if l == nil || level < l.min {
		return
	}
	msg := fmt.Sprintf(format, args...)

	var parts []string
	for _, part := range strings.Split(msg, "\n") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	msg = strings.Join(parts, " ")
	
	tag := "[" + level.String() + "]"
	date := l.now().Format("2006-01-02 15:04:05")
	line := fmt.Sprintf("%s %-7s %s\n", date, tag, msg)

	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.out, "%s", line)
}

func (l *Logger) Debug(format string, args ...any) {
	l.log(Debug, format, args...)
}

func (l *Logger) Info(format string, args ...any) {
	l.log(Info, format, args...)
}

func (l *Logger) Warn(format string, args ...any) {
	l.log(Warn, format, args...)
}

func (l *Logger) Error(format string, args ...any) {
	l.log(Error, format, args...)
}

func Open(path string, min Level) (*Logger, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("open log: %w", err)
	}
	l := New(file, min)
	l.file = file
	return l, nil
}

func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
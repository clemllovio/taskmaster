package cmdline

import (
	"slices"
	"testing"
)

func TestSplit(t *testing.T) {
	tests := []struct {
		name string
		cmd  string
		want string
		args []string
	}{
		{
			name: "simple command",
			cmd:  "echo",
			want: "echo",
		},
		{
			name: "command with arguments",
			cmd:  "echo hello world",
			want: "echo",
			args: []string{"hello", "world"},
		},
		{
			name: "leading and repeated whitespace",
			cmd:  "  echo\t hello\nworld  ",
			want: "echo",
			args: []string{"hello", "world"},
		},
		{
			name: "double quoted argument",
			cmd:  `echo "hello world"`,
			want: "echo",
			args: []string{"hello world"},
		},
		{
			name: "single quoted argument",
			cmd:  `echo 'hello world'`,
			want: "echo",
			args: []string{"hello world"},
		},
		{
			name: "empty quoted arguments",
			cmd:  `echo "" ''`,
			want: "echo",
			args: []string{"", ""},
		},
		{
			name: "mixed quoted and unquoted arguments",
			cmd:  `printf '%s' "hello world" end`,
			want: "printf",
			args: []string{"%s", "hello world", "end"},
		},
		{
			name: "escaped character outside quotes",
			cmd:  `echo hello\ world`,
			want: "echo",
			args: []string{"hello world"},
		},
		{
			name: "escaped quote and backslash inside double quotes",
			cmd:  `echo "say \"hello\" from C:\\tmp"`,
			want: "echo",
			args: []string{`say "hello" from C:\tmp`},
		},
		{
			name: "backslash has no special escape meaning inside single quotes",
			cmd:  `echo 'C:\tmp'`,
			want: "echo",
			args: []string{`C:\tmp`},
		},
		{
			name: "unicode arguments",
			cmd:  `echo "héllo 世界"`,
			want: "echo",
			args: []string{"héllo 世界"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotArgs, err := Split(tt.cmd)
			if err != nil {
				t.Fatalf("split(%q) returned unexpected error: %v", tt.cmd, err)
			}
			if got != tt.want {
				t.Errorf("split(%q) command = %q; want %q", tt.cmd, got, tt.want)
			}
			if !slices.Equal(gotArgs, tt.args) {
				t.Errorf("split(%q) arguments = %#v; want %#v", tt.cmd, gotArgs, tt.args)
			}
		})
	}
}

func TestSplitErrors(t *testing.T) {
	tests := []struct {
		name string
		cmd  string
		want error
	}{
		{
			name: "empty command",
			cmd:  "",
			want: ErrEmptyCmd,
		},
		{
			name: "whitespace only command",
			cmd:  " \t\n ",
			want: ErrEmptyCmd,
		},
		{
			name: "empty command from empty double quotes",
			cmd:  `""`,
			want: ErrEmptyCmd,
		},
		{
			name: "trailing backslash",
			cmd:  `echo hello\`,
			want: ErrTrailingBackslash,
		},
		{
			name: "unclosed single quote",
			cmd:  `echo 'hello`,
			want: ErrUnclosedQuote,
		},
		{
			name: "unclosed double quote",
			cmd:  `echo "hello`,
			want: ErrUnclosedQuote,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, args, err := Split(tt.cmd)
			if err != tt.want {
				t.Fatalf("split(%q) error = %v; want %v", tt.cmd, err, tt.want)
			}
			if got != "" {
				t.Errorf("split(%q) command = %q; want empty command", tt.cmd, got)
			}
			if args != nil {
				t.Errorf("split(%q) arguments = %#v; want nil", tt.cmd, args)
			}
		})
	}
}

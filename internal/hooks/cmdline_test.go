package hooks

import "testing"

// cmd /S /C strips exactly the outer quotes we add, so the user's own quotes survive.
func TestWindowsCmdLine(t *testing.T) {
	cases := map[string]string{
		`echo hi`:                      `cmd /S /C "echo hi"`,
		`"C:\Program Files\x.exe" "a"`: `cmd /S /C ""C:\Program Files\x.exe" "a""`,
	}
	for in, want := range cases {
		if got := windowsCmdLine(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

package pkg

import "testing"

func TestVersionStringUsesPackagedCommit(t *testing.T) {
	previous := Commit
	t.Cleanup(func() { Commit = previous })
	Commit = "123456789abcdef"
	if got, want := VersionString(), "Version: "+Version+" Commit: "+Commit; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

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

func TestDevelopmentVersion(t *testing.T) {
	previousVersion, previousCommit := buildVersion, Commit
	t.Cleanup(func() { buildVersion, Commit = previousVersion, previousCommit })
	Commit = "123456789abcdef"
	buildVersion = Version + "-dev.12+" + Commit[:8]
	if got, want := VersionString(), "Version: "+buildVersion+" Commit: "+Commit; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

//go:build !windows

package fs

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TODO fail on windows
func TestValidatePath(t *testing.T) {
	type args struct {
		p string
	}
	tests := []struct {
		name    string
		args    args
		want    string
		wantErr bool
	}{
		{
			name:    "empty path",
			args:    args{p: ""},
			want:    "/",
			wantErr: false,
		},
		{
			name:    "invalid path",
			args:    args{p: "foo"},
			want:    "",
			wantErr: true,
		},
		{
			name:    "valid path",
			args:    args{p: "/foo"},
			want:    "/foo",
			wantErr: false,
		},
		{
			name:    "valid path with trailing slash",
			args:    args{p: "/foo/"},
			want:    "/foo",
			wantErr: false,
		},
		{
			name:    "valid path with multiple slashes",
			args:    args{p: "/foo//bar"},
			want:    "/foo/bar",
			wantErr: false,
		},
		{
			name:    "valid path with dot",
			args:    args{p: "/foo/./bar"},
			want:    "/foo/bar",
			wantErr: false,
		},
		{
			name:    "valid path with double dots",
			args:    args{p: "/foo/../bar"},
			want:    "/bar",
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ValidatePath(tt.args.p)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidatePath() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("ValidatePath() got = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestClean(t *testing.T) {
	fmt.Println(filepath.Clean("/"))
	fmt.Println(filepath.Clean("/foo"))
	fmt.Println(filepath.Clean("/foo/"))
	fmt.Println(filepath.Clean(""))
}

func TestLocalizeHandlesValidPath(t *testing.T) {
	path := "/test/file.txt"
	path2 := "test/file2.txt"
	wp, err := filepath.Localize(path2)
	t.Log(wp)
	assert.NoError(t, err)
	_, err = filepath.Localize(path)
	assert.Error(t, err)

}

// TODO fail on windows, return C:
func TestDirsReturnsRootDirectory(t *testing.T) {
	dirs, err := Dirs("/")
	assert.NoError(t, err)
	assert.NotNil(t, dirs)
	assert.GreaterOrEqual(t, len(dirs), 1)
	assert.Equal(t, "/", dirs[0].Name)
	assert.Equal(t, "/", dirs[0].Path)
}

// TODO fail on windows, return C:
func TestDirsHandlesEmptyPath(t *testing.T) {
	dirs, err := Dirs("")
	assert.NoError(t, err)
	assert.NotNil(t, dirs)
	assert.GreaterOrEqual(t, len(dirs), 1)
	assert.Equal(t, "/", dirs[0].Name)
	assert.Equal(t, "/", dirs[0].Path)
}

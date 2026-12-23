// Package buildinfo resolves the service version and commit from build flags
// with a fallback to Go's embedded build information.
package buildinfo

import "runtime/debug"

// Set at build time with -ldflags "-X .../internal/buildinfo.Version=...".
var (
	Version string
	Commit  string
)

// Resolve returns the version and commit, using ldflags values first and
// runtime/debug build info when available.
func Resolve() (version, commit string) {
	version, commit = Version, Commit
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return version, commit
	}
	if version == "" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	if commit == "" {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				commit = setting.Value
				break
			}
		}
	}
	return version, commit
}

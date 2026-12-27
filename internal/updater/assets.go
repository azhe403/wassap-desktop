package updater

// AssetName returns the GitHub Release asset for a platform/arch pair. Platforms
// without an entry cannot update themselves.
func AssetName(goos, goarch string) (string, bool) {
	switch {
	case goos == "windows" && goarch == "amd64":
		return "wassap-desktop-windows-amd64.exe", true
	case goos == "windows" && goarch == "arm64":
		return "wassap-desktop-windows-arm64.exe", true
	case goos == "linux" && goarch == "amd64":
		return "wassap-desktop-linux-amd64", true
	default:
		return "", false
	}
}

package domain

const (
	OutputSysDirPath         = "dist/sys-info"
	OutputScriptsDirPath     = "dist"
	JsonOutputPath           = OutputSysDirPath + "/package.json"
	ScriptOutputPath         = OutputScriptsDirPath + "/setup.sh"
	DotfileOutputPath        = "dist/dotfile-backup.tar.gz"
	OsReleasePath            = "/etc/os-release"
	RestoreScriptPath        = "dist/restored_packages_install.sh"
	SystemdDirPath           = "/etc/systemd/system"
	SystemCrontabDefaultPath = "/etc/crontab"
	CronDDirPath             = "/etc/cron.d"
	UnifiedTarballBasePath   = "dist/unified-backup-%s.tar.gz"

	DebianInstallCmd   = "sudo apt-get install -y"
	ArchInstallCmd     = "sudo pacman -S --needed --noconfirm"
	RhelInstallCmd     = "sudo dnf install -y"
	VoidInstallCmd     = "sudo xbps-install -y"
	OpenSUSEInstallCmd = "sudo zypper install -y"
	AlpineInstallCmd   = "sudo apk add"
	NixOSInstallCmd    = "nix-env -iA"
	GentooInstallCmd   = "sudo emerge -q"
	AURInstallCmd      = "yay -S --needed --noconfirm"

	// Where openSUSE, Alpine and Gentoo record the packages the user chose.
	ZyppAutoInstalledPath = "/var/lib/zypp/AutoInstalled"
	ApkWorldPath          = "/etc/apk/world"
	PortageWorldPath      = "/var/lib/portage/world"
)

var DotfilePaths = []string{
	"~/.bashrc",
	"~/.zshrc",
	"~/.vimrc",
	"~/.config",
	"~/.gitconfig",
	"~/.profile",
}

// SensitiveDotfilePaths can hold passwords and tokens, so they are backed up
// only when the user says yes: shell history, under bash's, zsh's and fish's
// usual names, and npm's settings, which can hold an auth token.
var SensitiveDotfilePaths = []string{
	"~/.bash_history",
	"~/.zsh_history",
	"~/.zhistory",
	"~/.histfile",
	"~/.local/share/fish/fish_history",
	"~/.npmrc",
}

// DotfileExcludedNames are left out wherever they appear inside a dotfile
// folder: caches, logs and crash reports, dependency trees, editor and browser
// history (VS Code's History keeps copies of edited files), and the logins and
// site data that browsers and Electron apps keep. Names ending in .log are left
// out too, and so are empty lock files.
var DotfileExcludedNames = []string{
	"cache", "Cache", "Code Cache", "GPUCache", "CachedData", "CachedExtensionVSIXs",
	"DawnCache", "DawnGraphiteCache", "DawnWebGPUCache", "GrShaderCache", "ShaderCache",
	"Service Worker", "blob_storage", "workspaceStorage", "eln-cache", "node_modules", "History",
	"log", "logs", "Crashpad", "Crash Reports",
	"SingletonLock", "SingletonCookie", "SingletonSocket",
	"Cookies", "Cookies-journal", "Login Data", "Login Data-journal", "Web Data", "Web Data-journal",
	"Local Storage", "Session Storage", "IndexedDB", "WebStorage",
}

// DotfileExcludedPaths, relative to $HOME, are left out: browser profiles,
// which are planned as their own section (CFG-06), and the unsaved files VS
// Code and its forks keep. Other Chromium-family browsers are recognised by
// their folder layout.
var DotfileExcludedPaths = []string{
	".config/google-chrome", ".config/google-chrome-beta", ".config/google-chrome-unstable",
	".config/chromium", ".config/BraveSoftware", ".config/vivaldi", ".config/vivaldi-snapshot",
	".config/microsoft-edge", ".config/microsoft-edge-beta", ".config/microsoft-edge-dev",
	".config/opera", ".config/opera-beta", ".config/opera-developer", ".config/mozilla",
	".config/Code/Backups", ".config/Code - OSS/Backups", ".config/VSCodium/Backups", ".config/Cursor/Backups",
}

// DotfileCredentialPaths, relative to $HOME, hold tokens or private keys, so
// they are left out of the dotfiles with a warning. Added as extra key
// locations, they are backed up encrypted instead. Files whose names end in
// .key or key.pem are treated the same way.
var DotfileCredentialPaths = []string{
	".config/gcloud", ".config/gh/hosts.yml", ".config/git/credentials", ".config/github-copilot",
	".config/sops/age", ".config/rclone/rclone.conf", ".config/hub", ".config/glab-cli/config.yml",
	".config/composer/auth.json",
}

var StandardKeyLocations = []string{
	"~/.ssh/",
	"~/.gnupg/",
}

// PackageManagedDirs hold units that come with the system: package folders,
// and the Nix store that NixOS links every unit from.
var PackageManagedDirs = []string{
	"/usr/lib/systemd/system/",
	"/lib/systemd/system/",
	"/usr/share/systemd/",
	"/nix/store/",
	"/etc/static/",
}

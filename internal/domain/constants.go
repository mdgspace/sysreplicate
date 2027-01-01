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

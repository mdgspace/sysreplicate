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

	DebianFetchCmd = `dpkg-query -W -f='${Package}\n' | sort > /tmp/all.txt
apt-mark showmanual | sort > /tmp/manual.txt
comm -12 /tmp/all.txt /tmp/manual.txt | xargs -r dpkg-query -W -f='${Package}=${Version}\n'
rm /tmp/all.txt /tmp/manual.txt`
	ArchOfficialFetchCmd = `pacman -Qen | cut -d' ' -f1`
	ArchYayFetchCmd      = `pacman -Qem | cut -d' ' -f1`
	RhelFetchCmd         = "rpm -qa"
	VoidFetchCmd         = "xbps-query -l"
	OpenSUSEFetchCmd     = "zypper search --installed-only | tail -n +3 | awk '{print $2}'"
	AlpineFetchCmd       = "apk info -v"
	NixOSFetchCmd        = "nix-env -q"
	GentooFetchCmd       = "ls /var/db/pkg/*/* | xargs -n1 basename"

	FlatpakFetchCmd = "flatpak list --app --columns=origin,application"
	SnapFetchCmd    = "snap list | awk 'NR>1 {print $1}'"
)

var DotfilePaths = []string{
	"~/.bashrc",
	"~/.zshrc",
	"~/.vimrc",
	"~/.config",
	"~/.bash_history",
	"~/.zsh_history",
	"~/.gitconfig",
	"~/.profile",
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

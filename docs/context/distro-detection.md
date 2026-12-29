# Distro detection

| Field | Value |
|---|---|
| Feature IDs | SYS-01 (detection and what's recorded), TR-01 (the target at restore) |
| Status | Shipped |
| Code | `internal/platform/distro.go`: `DetectDistro`, `extractField`, `resolveBaseDistro`, `knownDistros`, `osReleaseFiles`; `internal/domain/metadata.go`: `Distro`; `internal/core/backup/unified_backup.go`: `UnifiedBackupData`; `internal/core/backup/restore.go`: `RestoreFromBackup`, `warnAboutTarget`, `isKnownFamily`, `generateInstallScript`; `internal/ui/backup_integration.go`: `detectDistro`, `RunRestore`, `RunPackageReplication`; `internal/core/generator/scripts.go`: `writePackages`, `SkippedAURPackages` |
| Introduced in | Before this file existed; reworked in #46 |
| Last updated | 2026-12-29 |

## Summary

SysReplicate reads os-release to learn which distro it runs on and which family's package manager to use. A full backup (menu 1) and menu 3 record the distro, its family, its version and its variant. A restore (menu 2) detects the system it runs on, prints both, and builds the install script for that system's family. When the families differ, the restore warns that package names aren't translated.

## Scope

**In scope**
- Reading `ID`, `ID_LIKE`, `VERSION_ID` and `VARIANT_ID`, and mapping 20 names to nine families.
- Recording the distro in `unified_backup.json` and menu 3's `package.json`.
- Choosing the family the install script is built for at restore, and the warnings when that family is unknown or differs from the backup's.
- Leaving AUR packages out of the script on targets that aren't Arch-based.

**Out of scope**
- The script's sections and how they install: [`install-script.md`](install-script.md).
- Which packages are recorded: [`package-lists.md`](package-lists.md).
- Translating package names between families (TR-02 to TR-06).
- Building a plan for a distro other than the one running the restore (PLN-01).
- Immutable systems: detection by files instead of names (SYS-02) and installing on them (TR-14).
- Hardware and session details (SYS-03, SYS-04).

## How it works

1. `platform.DetectDistro` reads the first readable file in `osReleaseFiles`: `/etc/os-release`, `/usr/lib/os-release` (the spec's fallback), `/etc/lsb-release`, `/etc/issue`. Only os-release files have the fields it reads.
2. `extractField` takes the value of the first line starting with the key, trimmed of spaces and of single or double quotes. `ID` is lowercased, then `ID` and each `ID_LIKE` entry are looked up in `knownDistros`; the first match is the family. `VERSION_ID` and `VARIANT_ID` are kept as written.
3. It returns a `domain.Distro`. With no readable file, `ID` and `BaseDistro` are `unknown`. With no known match, `BaseDistro` is `unknown`.
4. Backup: `CreateUnifiedBackup` gets the distro through its `detectDistro` seam, prints it ("Detected distro: fedora 41 workstation (fedora family)"), lists packages for the family and stores the distro in `UnifiedBackupData`, which embeds `domain.Distro`. Menu 3 passes the same struct to `GenerateMetadata`.
5. Restore: `ui.RunRestore` calls `detectDistro()` and passes the result to `RestoreFromBackup(path, passphrase, target)`. The banner prints "Original system: user@host, <backup's distro>" and "This system: <target>".
6. Before writing the script, `warnAboutTarget` adds restore warnings:
   - the target's family is `unknown` (or empty): the script won't install any packages;
   - the backup's family is known and differs from the target's: names aren't translated, and the ones that differ will be listed at the end of the script;
   - the target isn't Arch-based and the script will list AUR packages (`generator.SkippedAURPackages`, so the warning and the script agree).
7. `generateInstallScript` calls `generator.GenerateInstallScript` with the target's family. In `writePackages`, a family other than `arch` gets "Skipped AUR packages: the AUR is only for Arch-based distros." and the names from `SkippedAURPackages` on the failed list, instead of the AUR section. That leaves out yay's own builds, which only matter on Arch, and snapd when there are snaps, since the Snap section installs it with the family's command.

## Design decisions

### D1. The script is built for the system running the restore, and `ui` detects it

- **Decision:** `ui.RunRestore` detects the distro and passes it into `RestoreFromBackup`. Core restore code doesn't read os-release.
- **Why:** the script runs on the new system, where the old family's package manager usually doesn't exist: an Ubuntu backup restored on Fedora wrote `apt-get` lines that all failed. Passing the target in keeps the restore testable on any host, including the `ui` tests, which can't replace the backup package's seams. It's also where a target chosen by the user would come in later (PLN-01).
- **Alternatives considered:** detecting inside `RestoreFromBackup` through the backup package's `detectDistro` seam: the `ui` tests would read the host's os-release and fail on CI's Ubuntu runners. Asking the user which distro this is: an extra prompt for something the system already says.

### D2. Across families, install the names anyway and warn

- **Decision:** when the families differ, the script still installs every official package with the new family's command, and the restore prints a warning.
- **Why:** many names are the same everywhere (`git`, `vim`, `curl`, `tmux`). The script already retries a failed batch one package at a time and lists what didn't install (see `install-script.md` D2), so the user gets every name that matches and a list of the rest. Until names are translated, that's the most that can come over.
- **Alternatives considered:** leaving official packages out across families: loses every name that does match. Refusing to restore across families: keys, dotfiles, services and cron don't depend on the family.

### D3. AUR packages only on Arch-based targets

- **Decision:** on a target outside the `arch` family, the AUR section is replaced by a message and the AUR names go on the failed list. yay is never set up. yay's own builds aren't listed, and neither is snapd when there are snaps to install.
- **Why:** the AUR and yay exist only on Arch-based systems; on Fedora, setting yay up would run `sudo pacman`. Listing the names tells the user what to find another way, often as a Flatpak. yay is of no use off Arch. snapd is usually in the AUR list of someone who used snaps on Arch, and the Snap section installs it from the new family's repos, so listing it would report a failure that didn't happen.
- **Alternatives considered:** dropping them silently: the user wouldn't know what's missing. Checking each name against the new family's repos: needs per-family queries, which belong to the Phase 1 `PackageManager`.

### D4. Flatpak apps and snaps go to every family

- **Decision:** the Flatpak and Snap sections stay, and `flatpak` or `snapd` is installed with the target's command when missing.
- **Why:** they are the same packages on every distro, so they are the part of a cross-family restore that always matches.
- **Alternatives considered:** skipping them with the AUR packages, as anything from the old family: they install the same way everywhere.

### D5. Compare families, not IDs

- **Decision:** the warning compares `BaseDistro`, so Manjaro to EndeavourOS or Ubuntu to Debian gets no warning.
- **Why:** inside a family, the package manager and most names are shared. Names that differ still show up in the script's failed list.
- **Alternatives considered:** warning whenever the IDs differ: a warning on most restores inside a family, where the script works.

### D6. Record version and variant; keep the archive's layout

- **Decision:** `domain.Distro` holds `ID`, `BaseDistro`, `VersionID` and `VariantID`, with the JSON names `distro`, `base_distro`, `distro_version_id` and `distro_variant_id`. `UnifiedBackupData` embeds it, so all four sit at the top level. The `distro` and `base_distro` fields in `system_info`, which were always empty, are gone.
- **Why:** older archives keep restoring, and older versions of SysReplicate can read new archives, because the fields they know are where they were. The version and variant are needed later to tell releases apart (Ubuntu 22.04 and 24.04 name some libraries differently) and to spot editions (Silverblue). Two copies of the distro, one always empty, misled readers.
- **Alternatives considered:** filling `system_info` and keeping the top-level fields: two places that could disagree. A nested `distro` object: older archives hold `distro` as a string, and would fail to parse.

### D7. Read `/usr/lib/os-release` and accept both quote styles

- **Decision:** `/usr/lib/os-release` is read when `/etc/os-release` is missing. Values lose surrounding spaces first, then single or double quotes.
- **Why:** the os-release spec names `/usr/lib/os-release` as the fallback, and allows either quote. Trimming the quotes first left `40"` in a file with CRLF line endings.

## Trade-offs

| We chose | We gave up | Why that's acceptable for now |
|---|---|---|
| Installing the same names on another family | Some failures in the script's output, and a slow one-at-a-time retry | The failed list says exactly what to install by hand |
| The target is always the running system | Preparing a script for another machine | That's the plan command (PLN-01) |
| A warning, not a prompt, when the families differ | The user can't stop before the dotfiles are written | Keys and dotfiles don't depend on the family; the script only runs when the user starts it |
| Recording the version without using it yet | Nothing | It's needed for translation and comparing releases |

## Intentional limitations (not bugs)

- `fedora` and `rhel` are separate families, so restoring between Fedora and AlmaLinux warns, even though both use dnf and share most names.
- Inside a family, a different release gets no warning; packages renamed between releases fail and are listed.
- On an unknown family, the script installs no packages, Flatpak and Snap included, because it has no command to install `flatpak` or `snapd` (see `install-script.md`).
- An immutable target gets the family's ordinary script, and the restore doesn't warn about it; only menu 1 warns (AGENTS.md §5, TR-14).
- Only os-release files have the fields; `/etc/lsb-release` and `/etc/issue` give an empty ID and an unknown family.
- When a key appears twice in os-release, the first line wins.

## Left for later

| Item | Why not now | VISION ID / where it would go |
|---|---|---|
| Choose the target (`plan --to <distro>`) | Needs the plan engine and CLI | PLN-01, UI-01 |
| Translate names between families | Needs the mapping database | TR-02 to TR-06 |
| Use the version to compare releases | Needs mapping data per release | TR-02 |
| Detect immutable systems by files; install on them | Separate features | SYS-02, TR-14 |
| Service names that differ between families (`sshd` and `ssh`) | Part of translation | TR-11 |

## Known issues

None.

## Edge cases handled

- No readable os-release on the new system: the restore warns, and the script skips packages but restores services and cron.
- os-release without an `ID` line: `ID` is empty and the family is `unknown`.
- Values in single or double quotes, or with CRLF line endings.
- Archives made before #46: the same top-level `distro` and `base_distro`, no version; the banner prints the distro without one, and the extra `system_info` keys are ignored.
- An archive whose family is `unknown` or missing: no family warning, since there are no official packages to translate.
- Archives made before #44 that hold `"yay_packages": [""]`: no AUR warning.
- An AUR list holding only yay, restored off Arch: nothing is listed and there is no AUR warning.
- snapd in the AUR list, with snaps, restored off Arch: the Snap section installs snapd, and it isn't listed.
- A target family that is empty, which `DetectDistro` never gives but a caller could: treated as unknown.

## Data format and compatibility

- `unified_backup.json` keeps `distro` and `base_distro` at the top level and adds `distro_version_id` and `distro_variant_id`, left out when os-release has none. Menu 3's `package.json` adds the same two fields.
- `system_info` no longer has `distro` and `base_distro`, in the full backup and in the keys-only `backup.json`. They were always empty.
- Older archives restore unchanged. There is no archive version bump.

## Security and privacy

os-release is readable by every user. The family only selects constant commands; the ID, version and variant are never written into the script, only into messages and the JSON.

## Testing

- `internal/platform/distro_test.go`: `DetectDistro` on 25 os-release fixtures, with versions and variants; the file order; fallbacks; `extractField` with quotes, CRLF and duplicate keys.
- `internal/core/backup/restore_test.go`: `warnAboutTarget` for every case above; an archive from before #46 parses.
- `internal/domain/metadata_test.go`: `Distro.Description`. It isn't named `String`: embedding would promote that onto `UnifiedBackupData`, and printing the backup data with `%v` would show only the distro.
- `internal/core/backup/backup_integration_test.go`: the round trip records the distro at the top level; `TestIntegrationRestoreOnAnotherDistro` restores a Manjaro backup on EndeavourOS, Fedora and an unknown family, and checks the banner, the warnings and the script.
- `internal/core/generator/scripts_test.go` and `scripts_integration_test.go`: `SkippedAURPackages`; off Arch, AUR packages are listed without yay or snapd, and yay is never set up.
- `internal/ui/ui_integration_test.go`: `RunRestore` uses `detectDistro`; `RunPackageReplication` writes the version and variant into `package.json`.
- By hand, checked on 2026-12-29: a small program that calls `CreateUnifiedBackup` and `RestoreFromBackup(..., platform.DetectDistro())`, built with `CGO_ENABLED=0` and run offline as a normal user. A backup made in an `alpine` container recorded `alpine 3.23.2`; restored in an `ubuntu` container, it printed both systems and the family warning, and wrote `apt-get` lines. The reverse wrote `apk add` lines. Both scripts pass `dash -n` and BusyBox `sh -n`.

## Changelog

| Date | PR | Change |
|---|---|---|
| 2026-12-29 | #46 | File created. The install script is built for the system being restored on, with warnings when its family is unknown or differs, and AUR packages listed off Arch (except yay, and snapd when there are snaps); the distro's version and variant are recorded; `/usr/lib/os-release` is read; quotes and CRLF are trimmed; the empty `system_info` distro fields are gone |

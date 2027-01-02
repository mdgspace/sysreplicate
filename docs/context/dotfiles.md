# Dotfile backup

| Field | Value |
|---|---|
| Feature IDs | CFG-01, CFG-02, CFG-07 (atuin not yet), SEC-05 (only `.npmrc`, in plain text) |
| Status | Shipped; shell history partial |
| Code | `internal/core/backup/dotfile_scanner.go`: `ScanDotfiles`, `walk`, `excluded`, `isSensitiveName`, `isCredential`, `isChromiumBrowser`, `isRuntimeLock`, `holdsKeys`, `add`; `unified_backup.go`: `backupDotfiles`, `printDotfiles`, `formatSize`, `printWarnings`, `createUnifiedTarball`; `dotfiles_backup.go`: `CreateDotfileBackup`; `restore.go`: `restoreDotfiles`, `replaceFile`; `key.go`: `GetCustomPaths` (the hint about credentials); `internal/domain/constants.go`: `DotfilePaths`, `SensitiveDotfilePaths`, `DotfileExcludedNames`, `DotfileExcludedPaths`, `DotfileCredentialPaths`; `internal/ui/backup_integration.go`: `askSensitiveDotfiles` |
| Introduced in | Before this file existed; `~/.config` walk, opt-in history and file-only storage in #47 |
| Last updated | 2027-01-02 |

## Summary

Backs up the user's shell and tool config files and the app settings in `~/.config`, unencrypted, and writes them back into the home folder on restore. It runs in menu 1 (full backup, under `dotfiles/` in the archive) and menu 5 (dotfiles only). Shell history and `~/.npmrc` are added only when the user says yes. Known credential files are left out with a warning that tells the user to add them as extra key locations, which backs them up encrypted.

## Scope

**In scope**
- The files in `domain.DotfilePaths`: `~/.bashrc`, `~/.zshrc`, `~/.vimrc`, `~/.gitconfig`, `~/.profile`, and everything in `~/.config` apart from the exclusions (D3, D4).
- When the user says yes: `domain.SensitiveDotfilePaths` (`~/.bash_history`, `~/.zsh_history`, `~/.zhistory`, `~/.histfile`, `~/.local/share/fish/fish_history`, `~/.npmrc`), and files in `~/.config` named like them (D2).
- Binary files, such as dconf's settings database.
- Restoring every `dotfiles/` entry of a full backup into the current home folder, with its recorded permission bits.

**Out of scope**
- Other app data: `~/.local/share` (CFG-03), settings outside XDG folders such as `~/.mozilla` (CFG-04), Flatpak app data (CFG-05), browser profiles (CFG-06).
- Credentials as dotfiles: they go through the key backup, encrypted ([`key-backup.md`](key-backup.md)). Finding every credential file automatically is SEC-05.
- Desktop settings as settings, such as `dconf dump` (DSK-01) or Plasma's layout (DSK-02). The files are copied; nothing reads them.
- Enabling restored systemd user units (ETC-04).
- Encrypting dotfiles (ARC-04), and choosing what to keep when a file already exists (RST-05).
- Restoring a dotfiles-only archive from menu 2 (README §12.2).

## How it works

1. `ui.RunUnifiedBackup` and `ui.RunDotfileBackup` ask "Back them up too? (y/N)" about shell history and `~/.npmrc` (`askSensitiveDotfiles`). Only `y` or `yes` means yes. Menu 1's key prompt (`GetCustomPaths`, asked next) mentions that credentials in `~/.config` are only backed up if typed there.
2. Menu 1 backs up keys first. `backupDotfiles` then calls `ScanDotfiles(includeSensitive, keyPaths)` with the paths of the keys it encrypted. Menu 5 has no keys and passes none.
3. `ScanDotfiles` goes through `DotfilePaths`, plus `SensitiveDotfilePaths` after them on a yes. A missing path is skipped quietly. A file (or a link to one) goes to `add`; a folder (or a link to one) is walked by `walk`.
4. `walk` reads each folder in name order and handles each entry:
   - `excluded` leaves it out without a warning. That covers a name in `DotfileExcludedNames` or ending in `.log`, a path in `DotfileExcludedPaths`, a Chromium-family browser folder (`isChromiumBrowser`), an empty or linked lock file (`isRuntimeLock`), and a file the backup holds as a key. On a no, it also covers a name that looks like shell history or npm settings (`isSensitiveName`).
   - `isCredential` matches a path in `DotfileCredentialPaths` or a file named `*.key` or `*key.pem`. It is left out with "it holds credentials; add it as an extra key location to back it up encrypted", or quietly when part of it was added as a key location (`holdsKeys`).
   - A link is skipped with a warning.
   - A subfolder is walked.
   - Anything else goes to `add`.
5. `add` keeps regular files only; sockets, pipes and devices are dropped quietly. A file over 16 MiB is skipped with a warning; so is one that can't be opened.
6. `ScanDotfiles` returns the files it kept, as `domain.Dotfile{Path, RealPath, Mode, Size}`, and an error with one "skipped ~/...: reason" line per warning. A file that disappears during the scan gets no warning. `printDotfiles` lists the files directly in `$HOME`, then a count and size for each folder. `printWarnings` prints the warnings.
7. Menu 1: `createUnifiedTarball` adds each file as `dotfiles/<RealPath>` with `generator.AddFileToTar`, and lists the files in `unified_backup.json`. Menu 5: `CreateDotfilesBackupTarball` writes `backup.json` and each file at its `RealPath`.
8. Restore: `restoreDotfiles` reads each regular `dotfiles/` entry, creates missing folders, and writes the file with `replaceFile`. `checkEntry` has already refused paths outside `$HOME`. `replaceFile` writes a new file in the same folder, gives it the recorded permission bits, then renames it over the old one. If the old path is a link to a file, that file is replaced.

## Design decisions

### D1. File contents live only in the archive, not in the JSON

- **Decision:** `domain.Dotfile` records the path, home-relative path, mode and size. The contents are only the `dotfiles/` entries. Binary files are backed up like any other.
- **Why:** restore always read the tar entries, never the JSON text. Keeping the text in the JSON as well stored every file twice, in plain text, and couldn't hold binary files, so those were left out of the full backup. With all of `~/.config`, the JSON would have held every settings file.
- **Alternatives considered:** base64 contents in the JSON: still twice, and bigger. Dropping the list from the JSON too: the list is what an archive reader or a future manifest (ARC-03) looks at without unpacking.

### D2. Shell history and `.npmrc` only when the user says yes, asked every time

- **Decision:** both menus that back up dotfiles ask, defaulting to no. The answer also covers files and folders inside `~/.config` named like them: `history`, `.history`, names ending in `_history`, `.zhistory`, `.histfile`, `npmrc` and `.npmrc`.
- **Why:** history holds typed passwords and tokens, and `.npmrc` can hold an npm auth token, while dotfiles aren't encrypted. Users who keep zsh files under `ZDOTDIR=~/.config/zsh` or point `NPM_CONFIG_USERCONFIG` at `~/.config/npm/npmrc` would otherwise get them backed up without being asked.
- **Alternatives considered:** never backing them up: some people want their history on the new machine. Encrypting them: encryption beyond keys is ARC-04 and SEC-05. A setting that remembers the answer: there is no config file yet (UI-05).

### D3. Walk `~/.config` with built-in exclusions, matched by name, path and layout

- **Decision:** what's left out without a warning:
  - Names in `DotfileExcludedNames`, at any depth:
    - caches: Chromium and Electron's `Cache`, `GPUCache`, `Code Cache` and the like, VS Code's `workspaceStorage`, Emacs's `eln-cache`;
    - `node_modules`, logs and crash reports;
    - editor and browser history (`History`);
    - the logins and site data browsers and Electron apps keep: `Cookies`, `Login Data`, `Local Storage`, `IndexedDB`, ...
  - Names ending in `.log`.
  - Lock files that are empty or links (`lock`, `LOCK`, `*.lock`, Electron's `Singleton*`). Lock files with contents, such as `flake.lock`, pin versions and are kept.
  - Exact paths in `DotfileExcludedPaths`.
  - Any folder that holds both a `Local State` file and a `Default` folder. That's a Chromium-family browser; Electron apps have a `Local State` but no `Default`.
- **Why:** settings are small text files. What makes `~/.config` big is caches, dependency trees and app data, and most of those follow a few naming patterns from Chromium and Electron. Matching whole names, not parts of them, avoids dropping a settings folder that merely contains "cache" in its name.
- **Alternatives considered:**
  - A list of known apps to include (the CFG-04 app catalog): far more work, and misses every app not listed.
  - Dropping only what's over a size: caches are many small files.
  - Every `*.lock`: drops `flake.lock` from home-manager's folder. Every file named `lock`: drops scripts such as i3 lock scripts.
  - Warning about every excluded file: thousands of lines for caches nobody wants.

### D4. Browser profiles stay out; credentials go through the key backup

- **Decision:**
  - **Browser profiles:** `DotfileExcludedPaths` holds the Chromium-family browsers' folders (`google-chrome`, `chromium`, `BraveSoftware`, `vivaldi`, `microsoft-edge`, `opera`, with the beta, dev or snapshot variants listed there) and `mozilla`, Firefox's folder on releases that use `~/.config`. Other Chromium-family browsers are recognised by their layout (D3). VS Code's and its forks' `Backups` (unsaved files) are in the same list. All of these are left out quietly.
  - **Credentials:** `DotfileCredentialPaths` holds known token and key stores: `gcloud`, the GitHub CLI's `gh/hosts.yml` (its `config.yml` is kept), git's `git/credentials`, `github-copilot`, SOPS's `sops/age`, `rclone/rclone.conf`, `hub`, `glab-cli/config.yml` and `composer/auth.json`. It is joined by any file whose name ends in `.key` or `key.pem`, such as KDE Connect's or Syncthing's private keys. Each is left out with a warning telling the user to add it as an extra key location.
  - **Keys under `~/.config`:** keys the user typed there are backed up encrypted by the key backup, and the scan leaves them out so they aren't also stored in plain text. A credential folder that holds such keys gets no warning.
  - The yes/no question doesn't reach any of these.
- **Why:**
  - A browser profile holds logged-in sessions and saved passwords, and is hundreds of megabytes. CFG-06 plans it as its own section, marked sensitive.
  - VISION's principle is that credentials are off unless chosen. The key prompt is the existing way to choose them, and it encrypts them. Restoring a device key such as Syncthing's is often wanted on a reinstall, so the warning says how to keep it, not just that it was dropped.
- **Alternatives considered:**
  - Including credentials under the history question: they would be stored in plain text.
  - Dropping them silently: the user wouldn't know a key is missing until the new machine needs it.
  - Excluding every `*.pem`: also drops public certificates.
  - A complete list of credential files: there are too many apps. The ones listed are common and hold tokens or private keys outright.

### D5. Links inside folders are skipped, with a warning; listed files are followed

- **Decision:** inside a walked folder, a link to a file or folder is left out with "links inside folders aren't backed up". A listed path that is a link is followed and backed up as the file or folder it points to, such as `~/.bashrc` pointing into a dotfiles repository, or all of `~/.config` linked elsewhere. Linked lock files are excluded (D3), so they don't warn.
- **Why:**
  - Links inside `~/.config` mostly point at something managed elsewhere. systemd's `*.wants` entries saved as copies would come back as plain files, which systemd ignores, and `systemctl --user enable` then fails because the file exists.
  - Stow and home-manager links point into a repository or the Nix store that holds the real copy.
  - Following folder links could also walk out of `~/.config`, as far as the whole home folder.
  - Listed files were always followed, and a link there is a deliberate choice of that file.
- **Alternatives considered:**
  - Following links like the key backup does ([`key-backup.md`](key-backup.md) D4): right for a handful of keys, wrong for `.wants` links.
  - Storing links as links: restore would have to create them safely, without later entries writing through them (RST-14).

### D6. One 16 MiB limit per file, with a warning

- **Decision:** any dotfile over 16 MiB, listed or found in a folder, is skipped with "larger than 16 MiB".
- **Why:** settings files are kilobytes; files this big are databases, caches or media. `AddFileToTar` holds each file in memory while writing it. One rule for every dotfile is easy to explain.
- **Alternatives considered:**
  - 64 MiB, as for keys: keys are few and precious, while `~/.config` can hold many large files.
  - A limit on the total: which files to drop once it's reached would be arbitrary. The size printed for each folder (D9) shows when a folder is bigger than expected.
  - Exempting listed files: a history file that big is rare, and the warning says what was skipped.

### D7. Problems are warnings; the backup carries on

- **Decision:** `ScanDotfiles` returns the files it could use, plus an error naming each file or folder it skipped: too big, a link, credentials, or unreadable. The backup prints each line as `Warning: ...` and goes on, as it does for package lists. A file that disappears mid-scan is dropped quietly. Only a missing home folder makes the scan return no files.
- **Why:** one unreadable folder, such as one left owned by root, shouldn't cost the rest of the settings, and the user should learn what was left out. Before, unreadable files were dropped silently.

### D8. Restore replaces a file instead of writing into it

- **Decision:** `replaceFile` writes a temporary file (`.sysreplicate-*`, mode 0600 until the recorded mode is set) in the target's folder and renames it over the target. A link to a file at the target is followed, so that file is replaced and the link stays. A broken link is replaced by the file.
- **Why:**
  - Programs keep some of these files open or mapped. dconf's clients (every GTK app, GNOME Shell) map `~/.config/dconf/user`. Truncating and rewriting it in place can make them read past the end of the new file and crash. A rename leaves them the old file until they reopen it.
  - A failed write no longer leaves a truncated file behind.
  - The temporary name is short, so files whose own names are near the 255-byte limit still restore.
- **Alternatives considered:**
  - Writing in place, as before: the crash above.
  - Replacing the link as well: turns a Stow or home-manager setup into plain files.
  - Falling back to writing in place when the folder isn't writable: brings the crash back for that case, which is rare in a home folder.

### D9. Print files in `$HOME`, count the rest

- **Decision:** the backup prints each file directly in `$HOME` and one "~/folder: N file(s), size" line per top folder, then the total with its size.
- **Why:** `~/.config` alone can add thousands of files. The size shows when something big got in.

## Trade-offs

| We chose | We gave up | Why that's acceptable for now |
|---|---|---|
| Exclusions by name, path and layout, no user choice | Control over what comes from `~/.config` | CFG-08 adds user excludes and includes; the lists cover the big and risky cases |
| App settings in plain text | Secrecy of tokens an app keeps in its settings, where no rule catches them | The menu and README say dotfiles aren't encrypted; known stores are caught; whole-archive encryption is ARC-04 |
| Credentials only through the key prompt | Those files on the new machine when the user ignores the warning | The warning names each one and says how to keep it |
| Skipping links inside folders | Settings linked in from a dotfiles repository | The warning names each one, and the repository already holds them |
| Copying settings files as they are | Settings that survive a different desktop or app version | DSK-01 to DSK-03 read desktop settings properly |
| Asking every time | A remembered answer | There is no config file yet (UI-05) |

## Intentional limitations (not bugs)

- Anything in `~/.config` that no rule excludes is backed up in plain text, including tokens an app keeps among its settings. Examples are fish's universal variables (`fish/fish_variables`) and JetBrains IDEs' password file (D3, D4).
- Links inside folders aren't backed up (D5).
- Files over 16 MiB are skipped. There is no limit on the total (D6).
- The `.log` rule also drops LevelDB journals (`000003.log`) in folders not otherwise excluded, so that data comes back without its latest writes.
- A lock file with contents, such as one holding a process ID, is kept (D3).
- A file that disappears between the scan and writing the archive stays in the JSON list. The full backup warns about it; the dotfiles-only backup leaves it out silently.
- Empty folders and folder permissions aren't kept. Restore creates missing folders with mode 0750, less the umask.
- Restore needs write access to each file's folder (D8).
- History kept elsewhere, such as a `$HISTFILE` under `~/.local/state`, isn't found.
- Apps running during the restore can save their old settings over the restored ones when they exit. GNOME's dconf service can do the same with `dconf/user`. Restore tells the user to log out and back in soon (RST-10 would restore from a text console).
- User units in `~/.config/systemd/user` come back as files, but aren't enabled: their `*.wants` links are skipped (D5, ETC-04).
- Restore overwrites existing files after the one `y` (AGENTS.md §5, RST-05).

## Left for later

| Item | Why not now | VISION ID / where it would go |
|---|---|---|
| User excludes and includes | Needs a config file or TUI | CFG-08, UI-05 |
| `~/.local/share` selection | Mostly data, needs its own exclude rules | CFG-03 |
| App catalog for settings outside XDG folders | Needs research per app | CFG-04 |
| Flatpak app data | Lives in `~/.var/app` | CFG-05 |
| Browser profiles | Sensitive and large; needs encryption and cache stripping | CFG-06 |
| atuin history | Its database and sync key need care | CFG-07 |
| Per-app selection | Needs a TUI list | CFG-09 |
| Finding and encrypting credentials without the key prompt, `.npmrc` included | Needs encryption beyond keys | SEC-05, ARC-04 |
| Desktop settings by their tools | Needs `dconf dump` and friends | DSK-01, DSK-02, DSK-03 |
| Enabling restored user units | Part of the automation feature | ETC-04 |
| Keeping a copy of files a restore replaces | Needs a conflict strategy | RST-05 |
| Per-file size, mode and hash in a manifest | Needs the versioned archive | ARC-03 |
| Restoring a dotfiles-only archive from menu 2 | Separate restore path | README §12.2 |

## Known issues

- None.

## Edge cases handled

- A listed file or folder that doesn't exist, or is a broken link: skipped quietly.
- A listed path that is a link to a file or folder: followed (D5).
- A socket, pipe or device, listed or in a folder: skipped quietly. A listed pipe used to hang the backup.
- An unreadable file or folder: warning, the rest is backed up.
- A file over 16 MiB: warning, skipped, without reading it.
- A file that disappears during the scan: skipped quietly.
- `$HOME` not set: no dotfiles, one warning.
- Binary files: backed up and restored byte for byte.
- An Electron app's folder, which has a `Local State` file: kept. A browser's folder, which also has a `Default` profile: left out.
- `flake.lock` and other lock files with contents: kept. Empty or linked lock files: left out.
- A key folder typed under `~/.config`: encrypted with the keys, not copied as dotfiles, and no credential warning for it.
- Restore over a file another program has open or mapped: that program keeps the old file (D8).
- Restore through a link at the target: the linked file is replaced, the link stays.
- Restore of a file whose name is near the 255-byte limit: works.
- Restore where a folder stands in the file's place: warning; the temporary file is removed.
- An archive entry pointing outside `$HOME`: the whole restore is refused before anything is written (`checkEntry`).

## Data format and compatibility

- `unified_backup.json` `dotfiles` and the dotfiles-only `backup.json` `files` hold `{path, real_path, mode, size}` per file, in scan order. Archives made before #47 have `is_dir` (with a `~/.config` entry and no files under it), `is_binary` and `content` instead of `size`. The old fields are ignored when read.
- `dotfiles/<real_path>` entries now include binary files and the files under `~/.config`. Restore has always read these entries, not the JSON, so archives from before and after #47 restore the same way, in either version.
- The dotfiles-only archive stores each file at its `real_path`, with no `dotfiles/` prefix and no hash, as before.

## Security and privacy

- Dotfiles aren't encrypted, in either archive. The menu says so when asking about history, and the full backup's summary says so.
- Shell history and `.npmrc` are only included on a yes (D2).
- Never included:
  - browser profiles, listed or recognised by their layout;
  - Electron apps' cookies and site data;
  - the credential stores in `DotfileCredentialPaths` and private key files named `*.key` or `*key.pem`;
  - keys the user added under `~/.config`, which are encrypted with the other keys.

  Tokens an app keeps among its other settings are included (see the limitations).
- Archives are written with mode 0600 (`generator.WriteTarGz`).
- Restore runs as the user, refuses entries outside `$HOME`, and doesn't create links from the archive. Each file gets its recorded permission bits, without setuid, setgid or sticky bits. A file being restored has mode 0600 until it's complete.

## Testing

- `internal/core/backup/dotfile_scanner_test.go`:
  - the default list and order with sizes, and the sensitive list;
  - `~/.config` with every kind of exclusion (`TestScanDotfilesWalksConfig`, `...Sensitive`): caches, `node_modules`, VS Code's history and backups, a listed and an unlisted Chromium-family browser, an Electron app, lock files with and without contents, credential stores and private keys, links, a pipe and a file over the limit;
  - keys typed under `~/.config` (`TestScanDotfilesLeavesOutKeys`), `~/.config` as a link;
  - unreadable files and folders, special and big listed files, no `$HOME`, a file that vanished;
  - `isSensitiveName`, `printDotfiles`, `formatSize`.
- `internal/core/backup/restore_test.go`:
  - `TestRestoreDotfiles`;
  - `TestRestoreDotfilesReplacesFiles`: an open copy keeps the old data, a link stays a link, a long name works, a folder in the way fails, and no temporary files are left;
  - `TestExtractBackupData` with a pre-#47 dotfile entry.
- `internal/core/backup/backup_integration_test.go`:
  - the round trip: files under `~/.config`, a binary dconf file, exclusions, no contents in the JSON, history and `.npmrc` left out;
  - `TestIntegrationUnifiedBackupSensitiveDotfiles`;
  - `TestIntegrationUnifiedBackupKeysUnderConfig`: keys typed under `~/.config` are only stored encrypted, and the credential warning and folder size are printed;
  - `TestIntegrationDotfilesOnlyBackup`, with a printed credential warning.
- `internal/ui`:
  - `TestAskSensitiveDotfiles`;
  - `TestRunUnifiedBackupPassesTheAnswer`, through the `createUnifiedBackup` seam;
  - `TestIntegrationMenuDotfileBackup` (each answer);
  - `TestIntegrationRunKeysBackup` (the credentials hint);
  - `TestIntegrationRunRestore`.
- `internal/core/generator/archive_test.go`: the dotfiles-only tarball.
- By hand, in containers only, for #47: a home with a realistic `~/.config` backed up on Ubuntu, then restored on Alpine over an open copy of `dconf/user` and a linked `.bashrc`.

## Changelog

| Date | PR | Change |
|---|---|---|
| 2027-01-02 | #47 | File created. `~/.config` walked with exclusions and a 16 MiB limit. Known credential files are left out with a warning and can be added as key locations; keys under `~/.config` aren't duplicated. Shell history and `.npmrc` are asked about. Contents are no longer in the JSON, and binary files are backed up. Restore replaces files |

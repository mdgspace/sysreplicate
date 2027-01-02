# Key backup

| Field | Value |
|---|---|
| Feature IDs | SEC-01, SEC-02, SEC-06, ARC-05 (hidden entry only) |
| Status | Shipped |
| Code | `internal/core/backup/search.go`: `searchStandardLocations`, `discoverKeyFiles`, `collectKeyFiles`, `isRuntimeFile`; `key.go`: `encryptKeyFiles`, `processCustomPaths`, `GetCustomPaths`, `CreateBackup`; `unified_backup.go`: `backupKeys`; `encrypt.go`: `EncryptFile`; `restore.go`: `decryptKeys`, `writeKeys`; `internal/ui/passphrase.go`: `readPassphrase`; `echo_linux.go`: `disableEcho`, `endBySignal` |
| Introduced in | Before this file existed; whole-folder backup in #38 |
| Last updated | 2027-01-02 |

## Summary

Backs up the user's SSH and GnuPG keys, plus any extra paths they type, encrypted with their passphrase. It runs in menu 1 (full backup) and menu 4 (keys only). Menu 2 writes the keys back to the paths they were read from.

## Scope

**In scope**
- Every file under `~/.ssh` and `~/.gnupg`, subfolders included.
- Extra paths typed at the "additional key locations" prompt: a file as is, a folder with everything in it.

**Out of scope**
- Password stores (SEC-03), GNOME Keyring and KWallet (SEC-04), cloud and developer credentials (SEC-05).
- A portable `gpg --export` of the keys (SEC-08).
- Restoring keys under a different username (RST-07).
- Restoring a keys-only archive from menu 2 (README §12.2).

## How it works

1. `searchStandardLocations` looks at `~/.ssh/` and `~/.gnupg/`. `processCustomPaths` turns typed paths into absolute locations, expanding `~/`.
2. `discoverKeyFiles` collects the files of each folder. `collectKeyFiles` walks the real folder tree and keeps every regular file, or symlink to one, except lock files and GnuPG's `random_seed` (`isRuntimeFile`). Symlinked folders are queued and followed afterwards. A folder whose real path was already visited is skipped.
3. `encryptKeyFiles` stats each file again. It skips anything that isn't a regular file or is over 64 MiB, encrypts the rest with AES-256-GCM (`EncryptFile`), and stores each as a `domain.EncryptedKey` keyed by its path, with its type (`ssh`, `gpg` or `custom`) and permission bits. Both backups call it.
4. The keys go into `encrypted_keys` in `unified_backup.json` (menu 1) or `backup.json` (menu 4).
5. On restore, `decryptKeys` decrypts every key in memory first. `writeKeys` then writes each one to its recorded path with its recorded mode, creating missing folders with mode 0700.

## Design decisions

### D1. Back up whole folders, not files whose names look like keys

- **Decision:** take every regular file in `~/.ssh`, `~/.gnupg` and typed folders.
- **Why:** key names are free-form. Name matching skipped private keys such as `~/.ssh/github` while keeping their `.pub` file. It also missed `config.d/`, `allowed_signers`, the modern GnuPG public keyring and revocation certificates. A missed private key is lost for good; an extra small file costs nothing.
- **Alternatives considered:**
  - A longer pattern list: always incomplete.
  - Reading `IdentityFile` from `~/.ssh/config`: misses keys loaded into the agent or passed with `-i`.

### D2. Copy `~/.gnupg` instead of running `gpg --export`

- **Decision:** back up the files of `~/.gnupg`.
- **Why:**
  - GnuPG 2.1+ asks for each secret key's passphrase on export, so a backup would show one prompt per key.
  - Copying needs no prompts and no `gpg` binary.
  - It keeps everything GnuPG reads: private keys, `pubring.kbx` or keyboxd's `public-keys.d/`, the trust database, revocation certificates and settings.
- **Alternatives considered:** `gpg --export-secret-keys`, `--export` and `--export-ownertrust`. These prompt during backup, need `gpg`, and drop revocation certificates and settings. Kept for later as a portable extra (SEC-08).

### D3. Skip sockets, pipes, lock files and `random_seed`

- **Decision:**
  - Only regular files are backed up.
  - `*.lock` and `.#lk*` files are skipped in every key folder.
  - GnuPG's `random_seed` is skipped.
- **Why:**
  - Sockets (`S.gpg-agent`, SSH control-master sockets) and pipes can't be copied, and reading a pipe blocks forever.
  - A lock file is runtime state wherever it is. A restored lock makes GnuPG think another process holds the keyring.
  - `random_seed` shouldn't be shared between two machines.

### D4. Follow symlinks, but walk real folders first

- **Decision:** a symlink to a file is saved as a copy of that file under the link's path. Symlinked folders are followed only after the whole real tree, and a folder already reached by its real path is not walked again.
- **Why:**
  - Dotfile managers link files and folders into `~/.ssh` (GNU Stow folds whole folders such as `config.d/` into one link), so skipping links would lose them.
  - Walking real folders first keeps a convenience link, such as `private-keys-link -> private-keys-v1.d`, from recording keys under a path that won't exist on the new machine.
  - Tracking real paths ends link loops.

### D5. Store each key under its original path

- **Decision:** the `encrypted_keys` map key is the file's absolute path.
- **Why:** the old ID (file name plus the path with `/` replaced by `_`) let `/a_b/c` and `/a/b/c` collide, silently dropping one key. An absolute path is unique. Restore also needs absolute paths: a relative typed path used to be stored relative and would have been restored under the current folder.

### D6. One failed file skips that file, not its folder

- **Decision:** a file that can't be read or encrypted prints a warning and the backup goes on.
- **Why:** the keys-only backup used to abandon the rest of the folder, so one unreadable file in `~/.gnupg` could lose every GPG key.

### D7. Cap each file at 64 MiB

- **Decision:** files over 64 MiB are skipped with a warning.
- **Why:** a typed folder is taken whole, and every file is held in memory until the archive is written. Typing a broad folder such as `~/.config` would otherwise fill memory. 64 MiB is far above any key file and above a very large `pubring.kbx`. The prompt also says that typed folders are taken whole.

### D8. Type the passphrase without echo

- **Decision:** while menus 1, 2 and 4 read the passphrase, `disableEcho` turns the terminal's echo off through termios and turns it on again afterwards. The line itself is still read by the menu's stdin scanner, as before. When stdin isn't a terminal, such as with piped input, nothing changes. Surrounding spaces are trimmed as they always were, so older backups open with the same passphrase. Line editing, Ctrl+C and Ctrl+D keep working. If Ctrl+C, `Ctrl+\`, SIGTERM or SIGHUP arrives while typing is hidden, typing is shown again, then the program ends by that signal. Signals are caught before echo is turned off, so none can slip in between.
- **Why:** anyone watching the screen could read the passphrase. Keeping the scanner means Ctrl+D still ends the prompt with "Failed to read passphrase". Showing typing again when the program is stopped keeps the user's shell from being left silent until they type `reset`. Ending by the signal, not with an exit status, lets a shell loop that runs the program stop on Ctrl+C.
- **Alternatives considered:**
  - `ReadPassword` from `golang.org/x/term` or `charmbracelet/x/term`: it ignores Ctrl+D on a terminal and keeps waiting, and it reads around the scanner.
  - Raw mode with our own line editing: more code, and the kernel already edits lines.
  - Refusing piped input: breaks scripted use and the tests.
  - Stars for each character: more code for no extra safety.

## Trade-offs

| We chose | We gave up | Why that's acceptable for now |
|---|---|---|
| Whole folders | Archives also hold non-key files kept in `~/.ssh`, such as notes | They are small, encrypted, and belong to the user's SSH setup |
| Copying `~/.gnupg` | Public keys stored by keyboxd can't be read by GnuPG 2.2 | Private keys, trust and settings still restore; the portable export is SEC-08 |
| Symlinks saved as copies | The link itself isn't restored | The data is safe; to relink, remove the restored copy and re-run the dotfile manager |

## Intentional limitations (not bugs)

- Everything in `~/.ssh` and `~/.gnupg` is backed up, including caches such as GnuPG's `crls.d/`. Choosing files by name is what D1 removed.
- A symlink comes back as a regular file (D4).
- A file whose name ends in `.lock` is never backed up, even in `~/.ssh` or a typed folder (D3).
- Files over 64 MiB are skipped (D7).

## Left for later

| Item | Why not now | VISION ID / where it would go |
|---|---|---|
| Portable GPG export (`gpg --export-secret-keys`, public keys, ownertrust) | Needs a passphrase prompt per secret key and a `gpg` binary | SEC-08 |
| Password stores, keyrings, cloud and developer credentials | Need opt-in prompts or a config file first | SEC-03, SEC-04, SEC-05 |
| Restoring keys under a new home folder | Needs path rewriting with a preview | RST-07 |
| Restoring keys-only archives from menu 2 | Separate restore path | README §12.2 |
| A passphrase strength check and an optional key file | Need their own design | ARC-05 |

## Known issues

- Keys are restored to the old machine's absolute paths, so a different username breaks key restore (AGENTS.md §5).
- Key paths in an archive aren't checked against the home folder before writing (RST-14).
- GnuPG public keys can be hidden after a restore when the two machines store them differently. Private keys are unaffected.
  - **keyboxd onto GnuPG 2.2:** a home that uses keyboxd (`public-keys.d/`, the default for new GnuPG 2.4 homes) restored on GnuPG 2.2 (Debian 12, Ubuntu 22.04, openSUSE Leap). Public keys must be imported again there.
  - **`use-keyboxd` on the new machine:** a `pubring.kbx` home restored where GnuPG already wrote `use-keyboxd` to `common.conf`. Removing that line makes GnuPG read the restored `pubring.kbx`.
  - The README FAQ gives both workarounds.

## Edge cases handled

- `~/.ssh` or `~/.gnupg` missing: skipped without a warning.
- Key folder reached through a symlink: walked, and paths are recorded under the link.
- Symlinked subfolder (for example a Stow-folded `config.d`): followed after the real folders; recorded under the link.
- Link loop, or a link back to a folder already walked: walked once.
- Broken symlink, socket, pipe or device, whether found in a folder or typed directly: skipped. A typed pipe used to hang the backup.
- File over 64 MiB: skipped with a warning.
- Unreadable file: warning, the rest is backed up.
- The same file found twice under the same path (a standard folder and a typed path): stored once.
- Relative typed path: made absolute.
- Typed folder under `~/.config`, such as `~/.config/sops/age`: its files are encrypted here, and the dotfile backup leaves them out, so they aren't also stored in plain text ([`dotfiles.md`](dotfiles.md) D4).
- `~/` in a typed path when `$HOME` can't be found: that path is skipped with a warning.
- Keys-only backup with no `dist/` folder yet: the folder is created.
- Ctrl+C, `Ctrl+\`, SIGTERM or SIGHUP at the hidden passphrase prompt: typing is shown again, then the program ends by that signal.
- Ctrl+D at the passphrase prompt: "Failed to read passphrase", as before.
- Passphrase piped in instead of typed: read as a line, as before.

## Data format and compatibility

- `encrypted_keys` maps each key's absolute original path to `{original_path, key_type, encrypted_data, permissions}`. Archives made before #38 use other map keys; restore reads `original_path`, so both work.
- `permissions` now holds only the permission bits. Older archives may hold the full mode; restore keeps only the permission bits either way.

## Security and privacy

- Each file is encrypted separately with AES-256-GCM, using a key derived from the passphrase with Argon2id (`encrypt.go`). No key file is written to the archive in plain text.
- Restore writes keys with their recorded modes and creates missing folders with mode 0700.
- The passphrase isn't shown while it's typed on a terminal (D8). There is no strength check yet (ARC-05).
- If `gpg-agent` or `keyboxd` is already running during a restore, it should be restarted (`gpgconf --kill all`) so it reads the restored files. Menu 2 says so in its next steps.

## Testing

- `internal/core/backup/search_test.go`: a fixture folder with every kind of file a key folder can hold:
  - custom-named keys, `config.d/`, and the GnuPG 2.4 layout;
  - symlinks to a file, to an outside folder, to an inside folder, back to the root, and broken;
  - a socket, a pipe, and runtime files.

  It also covers a symlinked key folder, and typed paths (including a relative one).
- `internal/core/backup/key_test.go`: encryption keyed by path; only permission bits recorded; unique IDs; a typed pipe and an oversized file skipped; an unreadable file that doesn't stop the rest.
- `internal/core/backup/backup_integration_test.go`: full and keys-only backups of a fake home, a wipe and restore with byte-identical keys and modes, and checks that runtime files stay out.
- `internal/ui/passphrase_test.go`: the passphrase read from a pipe and, through a stand-in terminal, with typing hidden and shown again, including Ctrl+D; menus 1 and 4 hide both prompts. `ui_integration_test.go` does the same for menu 2.
- `internal/ui/passphrase_linux_test.go`: `readPassphrase` in a child process on a real pseudo-terminal. Typing is hidden while it waits and shown again after Enter and after Ctrl+D. After Ctrl+C, SIGTERM and `Ctrl+\`, typing is shown again and the child ends by the signal (or, for `Ctrl+\`, by Go's stack dump).
- By hand, only in a VM or container: run menu 1 with a real `~/.ssh` and `~/.gnupg`, wipe them, restore with menu 2, then `ssh-add -l`, `gpg -K` and `gpg -k`.

## Changelog

| Date | PR | Change |
|---|---|---|
| 2026-12-25 | #38 | Whole-folder backup of `~/.ssh` and `~/.gnupg`; whole typed folders; symlinked folders followed; keys stored under their absolute path; per-file failures; 64 MiB cap; this file added |
| 2027-01-02 | #47 | Keys typed under `~/.config` are left out of the dotfiles, now that `~/.config` is backed up; the key prompt says credentials in `~/.config` need typing there; README section number updated (§12.2) |
| 2027-01-02 | #48 | The passphrase is typed without echo (D8); keys-only backups create `dist/`; removed the known issue about both |

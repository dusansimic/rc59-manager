# rc59-manager

rc59-manager helps a teacher manage the computers of a classroom from one place.
It is a single program. You start it on the teacher PC and use it in a web browser.

With it you can:

- push files and folders to all student computers,
- collect files back from the student computers,
- run a command on many computers,
- delete files (clean) on many computers,
- see which computers are online,
- keep a map (layout) of the classroom.

It uses SSH and `scp` to talk to the computers. You do not install anything on them.

## Requirements

On the teacher PC:

- Linux, 64-bit (`amd64`).
- A web browser.

On each student computer (target machine):

- `sshd` that allows password login.
- `scp` (the OpenSSH server package has it).
- A manage account (for example `teacher`) that can use `sudo` with its password.
- A target account (for example `student`). Files are pushed to its home folder.
- `getent` (part of libc tools, it is on all common Linux systems).

## Download

Get `rc59-manager-linux-amd64` and `SHA256SUMS` from the
[GitHub Releases page](https://github.com/dusansimic/rc59-manager/releases).
The program is a static Linux x86_64 binary. It has no dependencies.

Check the file and make it executable:

```sh
sha256sum -c SHA256SUMS
chmod +x rc59-manager-linux-amd64
```

No other file is needed. The web interface is inside the program.
Then run it (see _First start_).

## First start

```sh
./rc59-manager-linux-amd64
```

The program prints a link, for example `http://127.0.0.1:7459/?t=<token>`.
It also opens this link in your browser. Use this link to open the interface.
The link has a secret token. The browser keeps it in a cookie after the first visit.

If the port is busy, the program tries the next ports.

### Flags

| Flag                         | Meaning                                                              |
| ---------------------------- | -------------------------------------------------------------------- |
| `--db <file>`                | Database file. Default: `$XDG_DATA_HOME/rc59-manager/rc59.db`.       |
| `--listen <addr>`            | Listen address. Default: `127.0.0.1:7459`. Only loopback is allowed. |
| `--no-open`                  | Do not open the browser. Only print the link.                        |
| `--i-know-what-i-am-doing`   | Allow a `--listen` address that is not loopback. Not advised.        |
| `--dev`                      | Development mode. The token comes from `RCM_DEV_TOKEN`.              |
| `--dev-seed`                 | Development only. Make the `TEST` classroom from the test containers.|
| `--version`                  | Print the version and exit.                                          |

## Typical workflow

1. **Accounts.** Open _Accounts_. Add one manage account and one target account.
   Passwords of the manage account are not saved to disk (see Security).
2. **Classroom.** Open _Classrooms_ and make a new classroom. Choose the grid size,
   the default accounts and the default destination folder (for example `{home}/Desktop`).
3. **Hosts.** Open the _Hosts_ tab. Add hosts one by one, or use _Generate_ to make
   many names at once (for example `rc101` to `rc130`).
4. **Layout.** Open the _Layout_ tab. Put the hosts on the grid so it looks like the room.
   You can also add marks (teacher desk, aisle, door, label).
5. **Unlock.** Click the lock in the top bar and enter the manage account password.
   The program also asks for it when you start an operation.
6. **Operations.** On the classroom page, select hosts (click, or use All / Online only,
   or Shift + drag). Then use one of the tabs:
   - _Push_: send files to the hosts.
   - _Collect_: bring files back. They are saved in the collect folder
     (default `~/rc59-collected`), in `<classroom>/<date>_<job id>/<host>`.
   - _Run_: run a command (as manage account, root, or target account).
   - _Clean_: delete files. First do a dry run, then type the classroom name to confirm.
   - _Verify_: check login, sudo, target user and scp on the hosts.
7. **Jobs.** Open _Jobs_ to see old jobs and their output. If some hosts failed,
   open the job and use _Retry failed hosts_.

## Copy the database to another teacher PC

The database has accounts (without passwords), classrooms, layouts, hosts, trusted host keys
and job history.

- **Export and import.** In _Settings_ click _Export_ to download the file. On the other PC click
  _Import_ in _Settings_ and choose the file. Import replaces all data. You must unlock the
  accounts again after an import.
- **Copy the file.** Stop the program. Copy the database file (see `--db`) to the other PC.
  Start the program there with the same `--db` path.

## Security notes

- The program listens on localhost only. Other computers in the network cannot reach it.
- Every request needs the secret launch token (in the link, then in a cookie). The program also
  checks the `Host` header.
- Passwords of the manage account stay in memory only. They are removed after a time without use
  (_Settings_, default 60 minutes), when you click _Lock_, and when the program stops.
  A wrong password locks the account again, so a job does not try the wrong password on every host.
- The first time the program connects to a host it saves the SSH host key (TOFU).
  If the key changes later, the job fails with "Host key changed". If you reinstalled the
  machine, use _Settings_ > _Known hosts_ and click _Forget_ for that host (the next connection trusts the new key).
- Clean only works inside the home folder of the target user. A path with a symbolic link to
  outside folders is refused.

## Development

Tools are managed with [mise](https://mise.jdx.dev). Run `mise install` once.

```sh
mise run setup            # install frontend packages, choose free ports, write mise.local.toml
mise run dev              # backend and Vite dev server
mise run testenv:up       # 3 fake classroom computers (sshd in containers)
```

Tasks:

| Task                      | What it does                                                               |
| ------------------------- | -------------------------------------------------------------------------- |
| `setup`                   | Prepare a worktree (packages, ports, instance id, dev token).              |
| `gen`                     | Generate Go and TypeScript code from `proto/` and SQL (`buf`, `sqlc`).     |
| `dev`                     | Run `dev:backend` and `dev:frontend` together.                             |
| `fmt`                     | Format proto, Go and TypeScript code.                                      |
| `fmt:check`               | Check formatting without changing files.                                   |
| `lint`                    | Lint proto, Go, TypeScript and GitHub workflows.                           |
| `gen:check`               | Fail when generated code is older than `proto/` or SQL.                    |
| `test`                    | Unit tests (Go and Vitest). Two cores stay free.                           |
| `test:coverage`           | Unit tests with coverage (`backend/coverage.out`, `frontend/coverage/`).   |
| `testenv:up` / `down`     | Start / remove the fake classroom containers.                              |
| `test:integration`        | Go tests against the fake classroom.                                       |
| `test:e2e`                | Browser tests (Playwright). See below.                                     |
| `build`                   | Build the frontend and `dist/rc59-manager-linux-amd64`.                    |
| `build:check`             | Check that the binary is static and prints its version.                    |
| `dist`                    | Write `dist/SHA256SUMS` for the binary.                                    |

The first time you use `test:e2e`, install the browser: `cd frontend && pnpm exec playwright install chromium`.
The tests start the built program with `--dev --dev-seed` and a new database. The specs in
`frontend/e2e/` cover login, classroom and host management, navigation and the full
push / collect / run / clean / verify flow on the fake classroom.

### Tests

| Kind        | Where                                      | Command                     |
| ----------- | ------------------------------------------ | --------------------------- |
| Go unit     | `backend/**/*_test.go`                     | `mise run test`             |
| React unit  | `frontend/src/**/*.test.{ts,tsx}`          | `mise run test`             |
| Integration | Go files with the `integration` build tag  | `mise run test:integration` |
| End-to-end  | `frontend/e2e/*.spec.ts`                   | `mise run test:e2e`         |

### CI

`.github/workflows/ci.yml` runs on each pull request and each push to `main`. It has four jobs:
`lint` (lint, format and generated code checks), `unit` (with coverage artifact), `integration`
and `e2e` (Playwright report artifact on failure). All jobs use the same mise tools and tasks as
local development (`.github/actions/setup`).

`.github/workflows/release.yml` is the `Build` workflow. It runs on each pull request, each push
to `main`, each tag `v*` and by hand. It builds the static binary (`build`), checks it
(`build:check`), writes `SHA256SUMS` (`dist`) and uploads both files as an artifact.

#### Release

To make a release, push a tag that starts with `v`:

```sh
git tag -a v0.1.0 -m v0.1.0 && git push origin v0.1.0
```

The `Build` workflow checks that the binary version is the tag name. Then it makes a GitHub
release with the binary and `SHA256SUMS`, and writes the release notes.

Each worktree has its own ports and container names, because `mise run setup` writes random free
ports and an instance id to `mise.local.toml` (not committed). Two worktrees can run at the same time.

The fake classroom has the users `teacher` / `teacher` (sudo), `student` / `student` and
`strictuser` / `strictuser` (no sudo). Connection data is in `.dev/testhosts.json`.

Stack: Go backend (ConnectRPC, SQLite, pure Go SSH), React + TypeScript frontend (Vite,
React Router, shadcn/ui, Zustand, TanStack Form, connect-query). Types are in `proto/`.

## License

BSD 2-Clause. See `LICENSE`.

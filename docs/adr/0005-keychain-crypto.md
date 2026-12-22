# ADR 0005: Keychain crypto

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0005-keychain-crypto.md`

## Rule

**One encrypted file.** Keys live in `keychain`, in nodwyn's configuration directory,
sealed with XChaCha20-Poly1305 under a key derived from the passphrase with argon2id.
ADR 45 bounds what is read before the file is authenticated, and says how it is saved.

**A value goes in and is never shown again.** It leaves the package only through sink
functions, which write it into a request at the position its binding names, or into
the environment of the container runtime that starts a contained MCP server (ADR 23).
It is never a Scheme value, and no method over the socket returns one. A key replaced
in place keeps its class, so its bindings carry on.

**The passphrase is typed**, or comes from a systemd credential (below). It is never
read from an environment variable or an argument, which other processes can read.

**A keychain may have no passphrase.** It is the same file, sealed under the empty
passphrase, and every part of nodwyn opens it without asking. nodwyn tries that first,
at the cost of one key derivation. Such a file is as safe as its permissions (0600)
and no safer: whoever reads it, or a backup of it, can use every key. It is not
recommended, and that is said where one is made and in the console until a passphrase
is set.

**Changing or removing a passphrase needs the current one**, at the console too.
Being at the console lets a person use the keys where bindings allow; removing the
passphrase would let them read every key from the file. Each change uses a new salt.

**Several processes may hold it open.** A change takes a lock on `keychain.lock`, reads
the file again, applies the change and writes it back. A process still holding the
keychain after its passphrase changed goes on using the keys it has, and can change
nothing until it is unlocked again.

**A daemon may be given the passphrase by systemd**, as the credential
`nodwyn-keychain`, so that it opens by itself after a restart. This is opt-in. A
passphrase that does not open the keychain starts the daemon locked, with a line
saying so.

## Why

- Without the lock and the second read, each process sealed what it had in memory, and
  the last writer won.
- Some people will not type a passphrase, and a daemon started by a service manager
  has nobody to type one. The empty passphrase needed no new format.
- A systemd credential keeps the rule about the environment: the variable names a
  directory, and the passphrase is a file only that account can read, in memory.
- A daemon that exited on a wrong passphrase would be started again at once, for ever,
  and could never be unlocked from a console.
- The file has a version number that rises when it holds something an older binary
  would drop, such as OAuth2 tokens (ADR 24). That binary then refuses the file.

## Known limits

- Losing the passphrase loses the keys. They have to be registered again.
- While a daemon with a systemd credential runs, any process of the same account can
  read the passphrase. Against such code the keychain is as open as one with no
  passphrase. What is protected is the file at rest: a copy, a backup, a disk taken
  out. A task's file tools are refused that directory and the work box hides it; a
  command run with the box off can read it.
- Root, or whoever controls how the computer starts, has the keys either way.
- A credential sealed to the computer's TPM needs a system service: a user's unit has
  no access to it. That setup, and nodwyn started by such a unit, were not run.
- The operating system's own keyring was left as a later option and is not built.

## When it changed

- 2026-10-17: the passphrase may come from a systemd credential, and a task's file
  tools are refused the directory it is in.

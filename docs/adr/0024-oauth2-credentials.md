# ADR 0024: OAuth2 credentials — acquisition, refresh, scopes

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-22
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0024-oauth2-credentials.md`

[ADR 5](0005-keychain-crypto.md) keeps a key as one value that never changes. An OAuth2
credential is several values, expires, is replaced as it is used, and needs a browser
to obtain. What ADR 5 protects stays the same: the model and Scheme hold a reference,
and no token is ever a value they can read.

## Rule

1. **A credential has a kind**, `static` or `oauth2`. An `oauth2` one keeps its tokens,
   client, endpoints and scopes in the same encrypted file. Profiles ship for Google,
   Microsoft, GitHub, Notion and OpenAI, with narrow default scopes (`drive.file`, not
   `drive`), so that the easy way is the least privileged. Another provider's endpoints
   are given by hand. They must be https, or http on this computer.

2. **Only a person starts a sign-in.** It is Authorization Code with PKCE. A listener on
   `127.0.0.1`, at a random port, takes one answer within five minutes and checks its
   `state`. It is started from `nodwyn credential` or the console; from another device
   it needs a touch of the passkey. No primitive or tool reaches it, so nothing a model
   does can put a consent page in front of the person.

   When the browser is on another computer, it ends on an address that does not load.
   The person pastes that address into the console. Only this sign-in's own address is
   taken, it passes the same checks, and the first answer ends the sign-in.

3. **A token is refreshed inside the keychain, just before use.** This happens within a
   minute of its expiry, after the use itself was found to be bound.
   - The binding of the use authorises the refresh. A use that is refused never reaches
     the token endpoint, and the endpoint is fixed in the credential.
   - A session records every refresh as `cred.refresh`: class, host, expiry and result,
     never a token.
   - Refreshes of one credential take turns, across processes too, and start from what
     is on disk, so none writes back a token another has replaced.
   - When the provider refuses for good, the credential needs a new sign-in, and every
     use is refused with a message saying how. nodwyn never opens a browser during a
     turn. A network error does not do this.

4. **Scopes are part of what the person agrees to.** A binding may name scopes. It then
   covers the credential only if every scope the token was granted is among them. A
   question about an OAuth2 credential names its class, destination and scopes.

5. **Revoking asks the provider first**, then deletes. If the provider fails, the
   credential is kept, unless the person asks to delete it only here. Where a provider
   has no way to revoke, nodwyn says the tokens stay valid there.

**Authority can be taken back.** The console removes a binding as well as adding one.
Removing a credential there removes its class's bindings, since they would otherwise
apply to the next credential of that name. `nodwyn credential revoke` leaves them.

**A ChatGPT plan** can pay for OpenAI models in place of an API key:

- Its credential goes only as a bearer header to `GET /v1/models` and
  `POST /v1/responses` at `api.openai.com`, however broad its binding is.
- The sign-in endpoints are fixed in the code. A project's file cannot name one.
- The identity OpenAI returns is verified by its signature, and signing in again must be
  the same account. Another account is another class.
- nodwyn never falls back from the plan to an API key.

## Why

- **A refresh has no question** because one would mean a prompt or a browser in the
  middle of a turn. What bounds it is the binding of the use, the fixed endpoint, a
  request that carries only the client's own details and the refresh token, and the
  record.
- **No second binding for the refresh**: nobody could reason about it, and nobody would
  read a question about it.
- **PKCE is the protection**, not a client secret: a program on a person's computer
  cannot keep one. It is also why pasting the address weakens nothing. The code in it is
  useless without the verifier, which stays in the daemon.
- **Class alone does not tell the person enough.** "Google Drive, all of it" and "Google
  Drive, the files this app made" are the same class.
- **An omitted field in OpenAI's refresh is not a refusal.** The standard allows leaving
  out the refresh token and scopes, so the verified ones stay. Refusing would send a
  working credential back to sign-in.
- **A keychain with OAuth2 credentials has a newer format version**, so that an older
  nodwyn refuses the file rather than rewrite it without them.

## Known limits

- The provider enforces scopes. nodwyn refuses to *use* a token beyond what its binding
  names, but one granted too much is broad at the provider.
- Tokens at rest are as safe as the keychain's passphrase, and one without a passphrase
  is as safe as the file's permissions.
- A refresh made while reviewing a server in Connections is not recorded, as there is no
  session.
- No client comes with nodwyn: the person registers one with the provider, except at
  OpenAI, which issues one during the sign-in.
- `nodwyn credential add --oauth2` needs a browser on the computer it runs on.
- Not built: MCP's own discovery and registration (a server that needs OAuth takes a
  credential with its endpoints given by hand), and a device-code sign-in, whose support
  differs by provider.
- Tests use a fake provider. A plan's eligibility and quota were not tested against
  OpenAI.

## When it changed

- 2026-09-30: built, from the terminal (W4).
- 2026-10-01: the Google Docs upload was the first tool to use it
  ([ADR 22](0022-cowork-workspaces-attachments-mcp.md), W5).
- 2026-10-02: signing in from the console.
- 2026-10-05: the ChatGPT plan.
- 2026-10-16: bindings can be removed from the console.
- 2026-10-17: a sign-in finishes from a pasted address.

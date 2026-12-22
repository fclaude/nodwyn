# ADR 0029: Optional tool parameters

- Status: **accepted**, as it stands on 2026-12-22. The code is Brote's `scheme` package.
- Date: 2026-09-28
- The full text, with its amendments: `git show 5c98baef:docs/adr/0029-optional-tool-parameters.md`

## Rule

A Go primitive may mark its last parameters `Optional`.

- They follow every required one, and a variadic primitive has none: `Register` refuses
  either mistake. The tool schema leaves them out of `required`.
- A call may stop before any of them. Those missing or `null` at the end are left off, so
  a handler, a guard checker or a preview checks how many arguments it got before it reads
  one by position.
- **One skipped before another that is given arrives as its type's empty value** (`""`,
  `0`, `#f`, `()`), so a handler treats the empty value as "not given".
- **A connected tool is the exception** (`SkipsAsVoid`, also set on the browser's tools).
  A skipped parameter arrives as void and is not sent, while `false`, `0` and `""` go to
  the server as the model gave them.
- **Arguments wrapped in a JSON string are unwrapped** (`TidyArgs`): the whole object, or
  a list or object parameter, sent as a string that holds exactly that JSON. It happens
  before the log, the strategy or the tool reads the call, and the log says so. Any other
  string is refused.
- A name the tool does not have is refused.

## Why

- With every parameter required, a tool could not gain an option without breaking its
  callers. Models went round through the shell: about 1,100 reads with `sed -n`, `head` and
  the like against 586 `fs-read` calls on the SWE-bench runs, outside the file tools' rules.
- Models pass options by name, not position. Refusing a skipped one caused 10 of 17 failed
  file tool calls on the first tasks.
- A server applies its own default to what is not sent, so a delete asked to be
  non-recursive went out recursive when `false` was dropped as empty.
- Wrapped arguments were 12 of 23 calls refused for their shape, among 12,109 results in
  161 logs, and each cost a round. The guard judges the same values as for the plain call.
- Ignoring an unknown `limit` would tell the model a bound applied that did not. ADR 38
  refuses unknown fields for the same reason.

## Known limits

- `register-tool` cannot declare an optional parameter: a Scheme tool's are all required
  until a use needs more.

## When it changed

- 2026-10-06: arguments wrapped in a JSON string are unwrapped.
- 2026-10-16: a connected tool tells "left out" from `false`, `0` and `""`.

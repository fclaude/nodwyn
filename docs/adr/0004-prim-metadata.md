# ADR 0004: Primitive metadata

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0004-prim-metadata.md`

## Rule

Every primitive is registered with a declaration of what it is, and the guard decides
from that declaration. It says:

- what it does, in a line the model reads too (a primitive without one is refused when
  it is registered);
- whether it can send bytes off the machine (`Egress`), whether nodwyn can undo it
  (`Irreversible`) and whether it touches the system (`Host`);
- its parameters, each with a name, a type, a description and, where the guard needs
  one, a **role**: `path`, `source`, `dest`, `payload`, `credential`, `method`,
  `position` or `argv`.

The tool schema the model sees is made from the same declaration.

**A `path` is what a primitive acts on; a `source` is a file it only reads**, whatever
else it does: the document `doc-export` converts, the file `google-doc-upload` sends.
Both are kept inside the task's folders and checked against the list of credential
files. A read-only folder may supply a `source` even to an irreversible primitive.

**A write is an irreversible primitive with a `path` and something to put there**, a
`payload` or a `source`. So `doc-export`'s target is treated as `fs-write`'s is, and an
upload, which has no `path`, is no write.

One thing is decided by name: which primitives the work box contains
(`prim.BoxedPrims`, ADR 65).

## Why

The guard must know what an argument is, a destination, a payload or a key, without a
special case for each primitive. With one declaration, what the model is offered and
what the guard judges cannot drift apart.

## Known limits

The guard believes the declaration. Registration checks that there is a description,
not that a primitive which sends data says so.

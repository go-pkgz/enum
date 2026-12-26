---
worth: later
where: internal/generator/enum.go.tmpl
added: 2026-12-26
---
# An alias is written into the parse map without quoting

The template puts an alias between quotes as is, so Go interprets a backslash in it. With `statusA` and
`// enum:alias=\x61` on `statusB`, the name check sees four characters, the generated key is `"a"`, and the
package fails with a duplicate key. Other escapes change the accepted alias without an error.

Fix: write the key with `printf "%q"`.

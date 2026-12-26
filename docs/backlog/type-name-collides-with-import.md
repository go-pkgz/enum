---
worth: later
where: internal/generator/enum.go.tmpl
added: 2026-12-26
---
# An enum type named driver collides with an import of the generated file

`type driver uint8` generated with `-sql` into its source directory passes generation, and the package fails with
`driver already declared through import of package driver ("database/sql/driver")`. It works without `-sql` and with
`-path` to another directory. From the template, `fmt` and `strings` collide the same way, and so do `bson`,
`bsontype` and `yaml` with their flags.

Fix: in the source directory, return an error when the type has the name of a package the generated file imports.

---
worth: yes
where: internal/generator/generator.go:parseConstBlock
added: 2026-12-26
---
# A constant of an imported type loses its width

`parseConstBlock` and `addConstBlock` record the type of a constant only when it is a plain name, so
`fs.FileMode` is dropped and the value is evaluated as untyped. `const modeNone fs.FileMode = 0` with
`const modeAll = ^modeNone` gives `ModeAll.Index()` -1, Go has 4294967295. With `type mode fs.FileMode`
declared in the package, the file generated into the source directory has the same wrong value and compiles.

Fix: tell an untyped constant from one with an unresolved type, and return an error when an operator such
as `^` needs a width that is not known.

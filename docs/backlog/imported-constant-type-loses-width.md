---
worth: yes
where: internal/generator/generator.go:Generate
added: 2026-12-26
---
# A value that depends on an imported type is not checked in another directory

With `const modeNone fs.FileMode = 0` and `const modeAll = ^modeNone`, the generator evaluates `modeAll` as -1 instead
of 4294967295, because it does not read other packages. A file generated into the source directory compares such a
value with the constant and does not compile if they differ. A file in another directory can't refer to the constant,
so the wrong value stays unnoticed.

Fix: return an error for such a value when the output is another directory. This would also reject expressions the
generator evaluates correctly, such as the complement of a `time.Duration` constant.

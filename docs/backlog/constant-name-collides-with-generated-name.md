---
worth: yes
where: internal/generator/generator.go:Generate
added: 2026-12-26
---
# A constant named statusValues collides with a generated name

A constant `statusValues` becomes the public variable `StatusValues`, which the template also declares as the
list of all values. Generation succeeds and the package fails with `StatusValues redeclared in this block`.
From the template, `statusNames` and `statusIter` collide the same way, and so does a constant named `status`
with the type itself.

Fix: return an error that names the constant and the reserved name before the file is written.

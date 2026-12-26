---
worth: later
where: internal/generator/enum.go.tmpl
added: 2026-12-26
---
# A constant with its own type does not compile next to a declared enum type

`type status uint8` with `const statusActive = uint8(1)` passes generation, but the block that marks the
constants as used has `var _ status = statusActive`, and Go rejects it: `cannot use statusActive (constant 1
of type uint8) as status value`.

Fix: don't assign the constant to the enum type there, `const _ = statusActive` is enough. It changes that
block in every regenerated file, with no effect on behavior, which is why it is not done yet.

---
worth: yes
where: internal/generator/constexpr.go:evalLen
added: 2026-12-26
---
# len in a constant expression has no int type

`evalLen` returns a value without a type, while `len` of a constant string is an `int` in Go. The division in
`len("abc") / 2.0 * 2` is then exact instead of integer, and the enum gets 3 where Go has 2.

Fix: set `typ: "int"` on the returned value, with a case in the evaluator tests.

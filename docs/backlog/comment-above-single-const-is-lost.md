---
worth: later
where: internal/generator/constexpr.go:addConstBlock
added: 2026-12-26
---
# A comment above a single const is not copied

With `// the first status` above `const statusA status = 1`, outside a `const ( )` block, the generated `StatusA`
has no comment. The same comment inside a block is copied. Go attaches it to the declaration (`GenDecl.Doc`), and
`collectValues` reads only the comments of the spec.

Fix: for a const without parentheses, use `GenDecl.Doc` when the spec gives no documentation text. An inline
`// enum:alias=a` is a comment but no text, so it must not hide the description. Aliases still come from it.

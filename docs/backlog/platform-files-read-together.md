---
worth: later
where: internal/generator/generator.go:Parse
added: 2026-12-26
---
# Files for different platforms are read together

`Parse` ignores file name suffixes and build constraints inside a package. With `statusOK = 1` in
`s_darwin.go` and `statusOK = 2` in `s_windows.go`, the last file by name wins, so on macOS
`StatusOK.Index()` is 2 while the constant is 1.

A type can differ the same way. With `type bits fs.FileMode` in `b_darwin.go` and `type bits uint16` in
`b_windows.go`, `const none bits = 0` and `const statusAll status = status(^none)` give 65535 on macOS, where Go
has 4294967295. The generated file does not compare a constant declared with the type of the enum. Without
`status` in the declaration it does, and does not compile on macOS.

One generated file can't hold both values. Fix: return an error when the same constant has two different
values in the package, or when a type used by an enum value has two different definitions. Reading only the
files of the current platform would make the output depend on where it is generated.

---
worth: later
where: internal/generator/generator.go:Parse
added: 2026-12-26
---
# Files for different platforms are read together

`Parse` ignores file name suffixes and build constraints inside a package. With `statusOK = 1` in
`s_darwin.go` and `statusOK = 2` in `s_windows.go`, the last file by name wins, so on macOS
`StatusOK.Index()` is 2 while the constant is 1.

One generated file can't hold both values. Fix: return an error when the same constant has two different
values in the package. Reading only the files of the current platform would make the output depend on where
it is generated.

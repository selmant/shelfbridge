# Contributing

Thanks for helping improve ShelfBridge.

## Before opening a pull request

1. Explain the user-visible behavior or bug being addressed.
2. Add or update focused tests for behavior changes.
3. Run `gofmt -w` on changed Go files and `go test ./...`.
4. Keep source adapters resilient: mirrors change, responses can be HTML, and upstream failures should not take down other sources.

Please do not commit credentials, cookies, private mirror URLs, generated binaries, or local `.env` files. By contributing, you agree that your contribution is provided under the repository's MIT License.

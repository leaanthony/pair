<img src="static/brand/pair.svg" width="160" alt="PAIR logo: sunlit mountains reflected above a crescent moon">

# PAIR

An image format that stores many similar screenshots, in light and dark mode, in
one small lossless file. Any single image can be extracted alone.

**Draft:** version 1 is not final. Keep your original images.

    go build -o pair ./cmd/pair
    ./pair pack -o dialogs.pair login.light.png login.dark.png
    ./pair info dialogs.pair
    ./pair unpack -d out -image login dialogs.pair

## Documentation

- [Introduction](docs/index.md)
- [Specification](docs/specification.md)
- [Reference implementation](docs/reference-implementation.md)
- [Tests](docs/tests.md)

The site uses [M-Press](https://github.com/leaanthony/mpress) 1.0.35. Run
`mpress dev` to read it locally, or `mpress build --strict` to build it.

## Licence

[MIT](LICENSE)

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

Read the [PAIR documentation](https://pair.leaanthony.com/) online.

- [Introduction](docs/index.md)
- [Specification](docs/specification.md)
- [Reference implementation](docs/reference-implementation.md)
- [Tests](docs/tests.md)

The site uses [M-Press](https://github.com/leaanthony/mpress) 1.0.38. Run
`mpress dev` to read it locally, or `mpress build --strict` to build it.

Cloudflare Workers Builds runs `bash scripts/build.sh` on every push to
`main`. After validation passes, Wrangler publishes `site/` to the
`pair-docs` Worker at [pair.leaanthony.com](https://pair.leaanthony.com/).

## Licence

[MIT](LICENSE)

<img src="static/brand/pair.svg" width="160" alt="PAIR logo: sunlit mountains reflected above a crescent moon">

# PAIR

An image format that stores many similar screenshots, in light and dark mode, in
one small lossless file. Any single image can be extracted alone.

Version 1 of the file format is final.

    go build -o pair ./cmd/pair
    ./pair pack -o dialogs.pair login.light.png login.dark.png
    ./pair info dialogs.pair
    ./pair unpack -d out -image login dialogs.pair
    ./pair js -d public

`pair js` writes the JavaScript decoder, which shows the images on a web page.

A file can also hold short clips of an interface, in light and dark:

    ./pair pack -every 40ms -o menu.pair frames/*.png

To make and edit files in a window, use [PAIR Studio](app/README.md).

## Documentation

[Try the interactive demo](https://pair.leaanthony.com/) or
[read the documentation](https://pair.leaanthony.com/docs/).

- [Introduction](docs/index.md)
- [Specification](docs/specification.md)
- [Reference implementation](docs/reference-implementation.md)
- [Tests](docs/tests.md)

The site uses [M-Press](https://github.com/leaanthony/mpress) 1.0.38. Run
`mpress dev` to read it locally, or `mpress build --strict` to build it.

The homepage is `static/index.html`. Page slugs in `docs/` keep the manual
under `/docs/`. The comparison uses the three scenes in `static/home/landscapes.pair`.
To extract all six PNGs, run `./pair unpack -d scenes static/home/landscapes.pair`.
The homepage uses [Geist](https://github.com/vercel/geist-font) under the
[SIL Open Font License](static/home/OFL.txt).

Cloudflare Workers Builds runs `bash scripts/build.sh` on every push to
`main`. After validation passes, Wrangler publishes `site/` to the
`pair-docs` Worker at [pair.leaanthony.com](https://pair.leaanthony.com/).

## Licence

[MIT](LICENSE)

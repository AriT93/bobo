# Random input test

This tool types random keys into bobo and resizes its window, with
[Bombadil](https://github.com/antithesishq/bombadil). It fails when bobo
crashes, exits with an error, draws broken characters or leaves the screen
blank.

```sh
go run ./internal/tools/randominput
```

It needs Docker. Nine runs of one minute take about four minutes. The first
time, it downloads the pinned Bombadil (16 to 20 MB) from GitHub and checks its
SHA-256. Use `-image` to pick a container image you already have; any Linux
image with a shell works.

bobo has keys that run shell commands and write files, and random keys reach
them. Never run `spec.ts` outside the container. The container has no network
and sees only the test files.

## Results

Each run prints its steps and the number of different screens it reached. A
run with too few screens fails, because it tested too little. Repeat it: bobo
may have quit early.

When a run fails, the tool keeps its folder and prints the path. The `.log`
file shows every step, and `out-*/trace` can be read with `bombadil trace`. Turn
an understood failure into a normal Go test.

## Limits

- Only the `http` engine and the pages in `pages/` are tested. Images, the
  mouse, sign-in and real websites are not.
- Keys are sent at least 60 ms apart. With faster keys, bobo holds back all
  input that follows an `esc`, and the run stays in one prompt.

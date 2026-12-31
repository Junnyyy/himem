# Changing the dashboard

Look at a change before you commit it. A golden file shows the text, but not the colours or the weight.

- `go run ./internal/top/testdata/look top typical` is the live screen, without a daemon. `Earlier` gets a row of dots every 15 s.
- `go test ./internal/top -run TestScreens -ansi DIR` writes each screen with its colours to `DIR`. Look at them on a dark and on a white background.
- A browser draws Braille in a second font that is wider than the first, so everything to the right of a graph moves. A terminal does not do that. Give each Braille character a width of `1ch` before you judge a picture.

# Changing the dashboard

Look at the screen before you commit a change. The golden files hold the text, but not the colours, the bold text, or the dim text.

- To see the live screen without a daemon, run `go run ./internal/top/testdata/look top typical`. `Earlier` gets a new row of dots every 15 s.
- To see the colours of every example, make a folder `DIR` and run `go test ./internal/top -run TestScreens -ansi DIR`. Look at the files on a dark and on a white background.
- Before you judge a picture from a browser, give each Braille character a width of `1ch`. A browser takes Braille from a wider font, so it moves everything to the right of a graph. A terminal does not.

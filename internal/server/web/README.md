# The built page

`build.sh` and `test.sh` build the page from [frontend/](../../../frontend) into `dist/`
here, and the server embeds it. `dist/` isn't committed. Without it, the server still runs
and its API works, but `/` says the page isn't built.

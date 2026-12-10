# Records docs/demo.gif from the demo plans, with fake gh and rex. Run from the repo root:
#   vhs docs/demo/demo.tape
Output docs/demo.gif
Require go
Set Shell "bash"
Set FontSize 14
Set Width 1560
Set Height 720
Set Padding 16
Set Theme "Catppuccin Mocha"
Set TypingSpeed 80ms

Hide
Type `export PATH="$PWD/docs/demo/bin:$PATH" PLANS_DIR="$PWD/docs/demo/plans" XDG_CONFIG_HOME="$(mktemp -d)" REX_BLOCK=demo` Enter
Type `mkdir -p "$XDG_CONFIG_HOME/plandeck" && printf 'auto_run = 2\n[agents.agy]\ncmd = ["agy"]\n' > "$XDG_CONFIG_HOME/plandeck/config.toml"` Enter
Type `go build -o "$XDG_CONFIG_HOME/pd" ./cmd/plandeck && clear && "$XDG_CONFIG_HOME/pd"` Enter
Sleep 4s
Up 6
Sleep 300ms
Show

Sleep 2.5s
Down Sleep 1.2s
Down Sleep 1.5s
Enter Sleep 3.5s
Escape Sleep 1s
Type "o" Sleep 3s
Type "o" Sleep 1s
Type "/web" Sleep 1.2s
Enter Sleep 1.5s
Escape Sleep 1s
Type "?" Sleep 3s
Escape Sleep 1s
Tab Sleep 2.5s
Tab Sleep 1.5s

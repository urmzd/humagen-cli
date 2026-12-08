Set Shell "bash"
Set FontSize 14
Set FontFamily "Menlo"
Set Width 960
Set Height 565
Set Padding 18
Set Theme "Molokai"
Set TypingSpeed 5ms

Hide
Type "cd /tmp; clear"
Enter
Sleep 500ms
Show
Type "$HUMAGEN_CLI_BINARY"
Enter
Sleep 6500ms
Type "/evals run --dr"
Sleep 600ms
Screenshot "showcase/cli-split/after-wide.png"
Sleep 700ms

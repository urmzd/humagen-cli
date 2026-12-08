Set Shell "bash"
Set FontSize 14
Set FontFamily "Menlo"
Set Width 555
Set Height 490
Set Padding 18
Set Theme "Builtin Light"
Set TypingSpeed 5ms

Hide
Type "cd examples/agents; clear"
Enter
Sleep 500ms
Show
Type "$HUMAGEN_CLI_BINARY --agents-dir ."
Enter
Sleep 6500ms
Type "/profile "
Sleep 600ms
Screenshot "showcase/workbench-profiles/after-narrow.png"
Sleep 700ms

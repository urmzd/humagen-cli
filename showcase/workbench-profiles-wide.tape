Set Shell "bash"
Set FontSize 14
Set FontFamily "Menlo"
Set Width 960
Set Height 565
Set Padding 18
Set Theme "Molokai"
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
Screenshot "showcase/workbench-profiles/after-wide.png"
Sleep 700ms

Tab
Sleep 500ms
Enter
Sleep 1200ms
Screenshot "showcase/workbench-profiles/active-wide.png"
Sleep 700ms

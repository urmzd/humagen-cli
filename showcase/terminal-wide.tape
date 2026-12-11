Set Shell "bash"
Set FontSize 14
Set FontFamily "Menlo"
Set Width 960
Set Height 565
Set Padding 18
Set Theme "Molokai"
Set TypingSpeed 15ms
Hide
Type "export PATH=$(dirname $HUMAGEN_CLI_BINARY):/usr/bin:/bin HUMAGEN_CLI_HOME=$(mktemp -d) PS1='$ '; clear"
Enter
Sleep 500ms
Show
Type "humagen"
Enter
Sleep 2000ms
Screenshot "showcase/terminal/first-run-wide.png"
Type "n"
Enter
Sleep 800ms
Hide
Type "export HUMAGEN_CLI_HOME=$HUMAGEN_TAPE_HOME; clear"
Enter
Sleep 300ms
Show
Type "humagen"
Enter
Sleep 3000ms
Type "/"
Sleep 1500ms
Screenshot "showcase/terminal/commands-wide.png"
Ctrl+C
Sleep 300ms
Type "@researcher and @writer: each give me one fact about terminals, in one line."
Sleep 300ms
Enter
Sleep 2500ms
Screenshot "showcase/terminal/working-wide.png"
Sleep 40000ms
Screenshot "showcase/terminal/session-wide.png"
Ctrl+C
Sleep 200ms
Ctrl+C
Sleep 500ms

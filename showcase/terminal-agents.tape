Set Shell "bash"
Set FontSize 14
Set FontFamily "Menlo"
Set Width 960
Set Height 620
Set Padding 18
Set Theme "Molokai"
Set TypingSpeed 10ms
Hide
Type "export PATH=$(dirname $HUMAGEN_CLI_BINARY):/usr/bin:/bin HUMAGEN_CLI_HOME=$HUMAGEN_TAPE_HOME PS1='$ '; clear"
Enter
Sleep 300ms
Show
Type "humagen"
Enter
Sleep 2500ms
Type "@researcher and @writer: each write two short paragraphs on the history of computer terminals."
Enter
Sleep 4500ms
Screenshot "showcase/terminal/agents-collapsed-wide.png"
Ctrl+O
Sleep 3000ms
Screenshot "showcase/terminal/agents-open-wide.png"
Tab
Enter
Sleep 1500ms
Screenshot "showcase/terminal/agents-one-wide.png"
Sleep 30000ms
Ctrl+C
Sleep 200ms
Ctrl+C
Sleep 300ms

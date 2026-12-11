Set Shell "bash"
Set FontSize 14
Set FontFamily "Menlo"
Set Width 960
Set Height 565
Set Padding 18
Set Theme "Molokai"
Set TypingSpeed 15ms
Hide
Type "export PATH=$(dirname $HUMAGEN_CLI_BINARY):/usr/bin:/bin HUMAGEN_CLI_HOME=$HUMAGEN_TAPE_HOME PS1='$ '; clear"
Enter
Sleep 300ms
Show
Type "humagen"
Enter
Sleep 2500ms
Type "Save a new agent named editor that reviews drafts in two sentences. Use the defaults and save it now."
Enter
Sleep 35000ms
Screenshot "showcase/terminal/approval-wide.png"
Sleep 500ms
Type "n"
Sleep 8000ms
Screenshot "showcase/terminal/denied-wide.png"
Ctrl+C
Sleep 200ms
Ctrl+C
Sleep 300ms

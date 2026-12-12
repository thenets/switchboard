// A real opencode screen (switchboard screen, 200x50), for FloatingTests.
let opencodeScreen = #"""
 • Project purpose from files    +

  ┃                                                                                                                                                             Project purpose from files
  ┃  [voice] You are being driven by voice through Switchboard. Messages marked [voice] come from Luiz, who is listening, not reading.
  ┃  When you finish handling each [voice] message, reply by running this shell command once, as your last step:                                                Context
  ┃    switchboard speak "<one or two short spoken sentences>"                                                                                                  7,003 tokens
  ┃  Say only what a listener needs: the outcome, or the one question you need answered. Keep code, tables, paths and long output on screen, never in the       4% used
  ┃  spoken line.
  ┃
  ┃  [voice] In one sentence, what does this project do? Look at the files in the current folder to answer.
  ┃

     I'll take a quick look at the project files.

     + 2 commands, 1 thought, 3 reads

     This is a small Go library called go-sentry that wraps Logrus logging and Sentry error reporting — its Init/NewSession set up a Sentry client, and its
     Panic/Fatal/Error/Warn/Info/Debug methods log via Logrus while pushing errors and messages to Sentry.

     Build · Big Pickle · 6.5s · 156.2 tok/s
















                                                                                                                                                                  ⬖ Getting started                ✕

                                                                                                                                                                    OpenCode includes free models so
                                                                                                                                                                    you can start immediately.

                                                                                                                                                                    Connect from 75+ providers to
                                                                                                                                                                    use other models, including
  ┃                                                                                                                                                                 Claude, GPT, Gemini etc
  ┃
  ┃                                                                                                                                                                 Connect provider        /connect
  ┃  Build · Big Pickle OpenCode
  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
  /work:main                                                                                                                      7.0K (4%)  ctrl+p commands    /work:main
"""#

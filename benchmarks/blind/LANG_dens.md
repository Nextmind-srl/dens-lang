## Language: Dens
Dens is a new language that transpiles to Go. You have never seen it: learn it ONLY from these two files
(you may read them as often as you like): /home/claude/blind/docs/DENS_AI_MANUAL.md and /home/claude/blind/docs/HELPDEV.md.
Work dir: /home/claude/blind/dens/realworld (put the .dens files there; a module can span several .dens files; `M main` + `F main()` makes a server binary).
Build (runs the inline TEST blocks too): `cd /home/claude/blind/dens && GOTOOLCHAIN=local /tmp/densx build realworld`
-> binary at /home/claude/blind/dens/.dens_build/realworld/realworld. Port: 8100.
Write as much as possible with Dens constructs and as little plain Go as possible, as the manual asks.

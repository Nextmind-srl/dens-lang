## Language: Dens
The backend is written in Dens, a language that transpiles to Go (Go-like syntax with a few one-line constructs).
If you need it, a reference manual is available: /home/claude/blind/docs_mod/DENS_MANUAL_WEB.md and /home/claude/blind/docs_mod/HELPDEV.md.
Work dir: /home/claude/edit/densO2 (the code is in realworld/*.dens).
Build (runs the inline TEST blocks too): `cd /home/claude/edit/densO2 && GOTOOLCHAIN=local /tmp/densx build realworld`
-> binary /home/claude/edit/densO2/.dens_build/realworld/realworld. Run it with `PORT=8442`. Port: 8442.

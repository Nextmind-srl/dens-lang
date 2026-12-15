# Run log
Build errors before first suite run:
- models.dens: `F articleView(...)->map[string]any{` unrecognized Dens directive -> changed return type to `any`
- users.dens: `FAIL a != b && users | ?(...) | count > 0` mismatched types -> wrapped the pipeline in parentheses
1 | partial (PUT routes mapped as P; run cut short) | fixed method letter U
2 | 157/157 | rebuilt after method fix, all pass

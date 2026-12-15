# Build errors before first suite run
- main.dens:143 and :274 'x.Field += id' mismatched types []int and int (+= append only works on plain slice variables): changed to x.Field = append(x.Field, id)

# Suite runs
Attempt 1: 157/157 (all 13 folders passed), no fixes needed after the build fix above

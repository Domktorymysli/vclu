### Grenton

- **Imported myGrenton pages keep the widgets that set a CLU user feature** - an on/off, a slider or a button on a feature defined in Object Manager comes in working; before, the import left the command out. The page calls the new `Wire.setVariable(clu, name, value)` ([#390](https://github.com/Domktorymysli/vclu/issues/390)).

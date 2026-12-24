### Automations

- **An automation can wait for a phrase** - `phrase({"zapal kanapa", "zapal kanapę"}, function() ... end)` runs when someone in the home says exactly one of these to the cloud app (letter case and punctuation do not count). A phrase belongs to one automation, and only someone who may use all its devices in the app can run it; the history shows who said it. The app has to support it too ([#507](https://github.com/Domktorymysli/vclu/issues/507)).

### Dashboards

- **Sections side by side and the header in a side column** for wall tablets: `section:part('half' | 'third' | 'quarter')` (also after `dash:floor()`) makes a section take that part of a wide screen (half on a portrait tablet, the whole width on a phone), and `dash:header():side()` puts the header's tiles and chips in a column on the left of a wide screen. Dashboards without them look as before; the definition gains the optional section fields `part` and `side` ([#401](https://github.com/Domktorymysli/vclu/issues/401)).

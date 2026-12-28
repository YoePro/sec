# Frågor till ägaren

Mindre frågor som dykt upp under arbetet. Större semantiska beslut ligger
i `missing-decisions.yaml`. Varje fråga säger vad jag har gjort så länge, så
att inget arbete står stilla. Besvarade frågor tas bort.

## Öppna

### 20. Får ett lokalt namn vara detsamma som ett fält i typen?

Ditt svar på fråga 12 var att en *parameter* får det. `let`, loopvariabler och
namn i `match` nämndes inte:

```sec
impl Cursor {
    fn NextLine() int {
        let mut line := self.line
        line += 1
        return line
    }
}
```

`names_scopes_visibility.md` § 8 förbjuder att ett namn döljer ett annat som
syns, och `line` syns utan `self.` i metoden. Ett äldre test godkänner ändå
just den här koden.

Jag provade ett förbud mot alla 2 714 källfiler i `sec/` och `testdata/`. Det
slår till på fyra ställen: två i en testfil och två i
`sec/stdlib/io/file.linux.amd64.sec`, där lokala `read` döljer metoden `read`.

**Så länge:** tillåtet, oförändrat.
**Mitt förslag:** tillåtet även för lokala namn, med samma regel som för
parametrar: det korta namnet är det lokala, `self.line` är fältet.

### 22. Ska `IsPositive` och `IsNegative` finnas på alla heltal med tecken?

`sec/core/int.sec` har båda som egenskaper, men `core-library.md` § 7.3 nämner
dem inte. `decimal` och `decimal128` har dem i regeln, även där som egenskaper.

**Så länge:** `int` har dem, regeln är oförändrad.
**Mitt förslag:** ja, som egenskaper på alla heltal med tecken, och § 7.3
kompletteras. Heltal utan tecken får dem inte.

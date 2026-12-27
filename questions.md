# Frågor till ägaren

Mindre frågor som dykt upp under arbetet. Större semantiska beslut ligger
i `missing-decisions.yaml`. Varje fråga säger vad jag har gjort så länge, så
att inget arbete står stilla. Besvarade frågor tas bort.

## Öppna

### 5. Får en typ med egen `free` jämföras med `==` utan egen metod?

`operators.md` § 51(7) säger att en egen `free` är ett starkt skäl att kräva en
uttrycklig jämförelse, men inte att det är ett krav. I dag jämförs
`type Handle struct { id: int }` med egen `free` fält för fält, som andra
structs.

**Så länge:** jämförelsen tillåts, oförändrat.
**Mitt förslag:** `==` kräver en egen jämförelsemetod för sådana typer, med ett
fel som säger det.

### 6. Får en generisk typ innehålla en *större* variant av sig själv bakom en pekare?

Ditt svar 2026-12-26 var att en länkad lista måste få finnas. Det får den:
`type Node[T] struct { v: T, next: Option[Owner[Node[T]]] }` innehåller samma
`Node[T]` och är tillåten oavsett svaret här. (Den kan ännu inte byggas nativt,
eftersom `Owner` saknar representation där. Det är en egen governance-punkt.)

Kvar är bara typer där argumentet växer för varje steg:
`type Grow[T] struct { v: T, next: Grow[Option[T]][] }` kräver `Grow[int]`,
`Grow[Option[int]]`, `Grow[Option[Option[int]]]` och så vidare utan slut.

**Så länge:** `sec check` godkänner typen, men `sec build` stannar när den
används. Motsvarande tillväxt mellan funktioner är ett fel (S1198).
**Mitt förslag:** fel S1198 även här. Länkade listor och träd påverkas inte.

### 7. Är en typ inuti en generisk `impl` en egen typ per instans?

Med `type Mark struct { item: T }` i `impl Box[T]`: är `Mark` i `Box[int]` en
annan typ än `Mark` i `Box[bool]`? `generics.md` § 5 tillåter nästlade
deklarationer men säger inte vilken identitet de får, och hur typen skrivs
utifrån är inte heller bestämt.

**Så länge:** nästlade typer som inte använder `T` fungerar. En som gör det
kan deklareras, men fältet förblir ett obestämt `T` när det används.
**Mitt förslag:** ja, en egen typ per instans, skriven `Box[int].Mark`
utifrån och `Mark` inne i `impl`, som statiska medlemmar redan fungerar.

### 8. Får ett vanligt namn fånga resten i `match`?

`match error { IOError.NotFound => 1  other => 0 }` godkänns i dag: `other`
binder hela värdet och räknas som en gren som fångar allt. Regelboken nämner
bara `_` för det (`flowcontrol_match.md` § 6), och kräver ett fel för en okänd
variant (§ 39). Följden är att en felstavad variant, `Nortfound => 1`, tyst
blir en gren som fångar allt.

**Så länge:** oförändrat. En okänd variant med typnamn, `IOError.Nortfound`,
är ett fel.
**Mitt förslag:** bara `_` fångar allt. Ett okänt namn blir "IOError has no
variant …". Det ändrar två testfiler men inget i `sec/`.

### 9. Får en typ i en annan modul uppfylla ett gränssnitt som har ett modulinternt krav?

`interface Part { fn Size() int  fn _Inner() int }` i modulen `lib` är öppet,
men `_Inner` syns bara inuti `lib`. En annan modul får inte anropa
`v._Inner()`. Däremot får den i dag skriva `impl P implements lib.Part` med en
egen `_Inner`.

**Så länge:** tillåtet, och `lib` kan anropa metoden.
**Mitt förslag:** fel. Ett krav som inte syns kan inte uppfyllas utifrån. Då
får man också ett enkelt sätt att skriva ett gränssnitt som bara den egna
modulen kan uppfylla.

### 12. Får en parameter heta som ett fält i samma typ?

```sec
type Counter struct { value: int }
impl Counter {
    init(value: int) { self.value = value }
}
```

`names_scopes_visibility.md` § 8 förbjuder att ett namn döljer ett annat som
syns. § 12.3 visar att fältet syns som bara `value` inne i `impl`, och § 23
räknar kontrollen av sådana medlemmar till det som saknas. Läst strikt är
exemplet ovan alltså ett fel, men mönstret är vanligt och tydligt.

**Så länge:** tillåtet. `value` är parametern och `self.value` är fältet.
**Mitt förslag:** behåll det tillåtet och skriv undantaget i § 8. `self.` gör
alltid klart vilket som menas.

### 13. Är en gren omöjlig om den bara är det på *det här* målet?

```sec
if uint.SizeOf == 8 {
    // 64 bitar
} else {
    // 32 bitar
}
```

En gren som bevisligen aldrig kan väljas är ett fel (S3002, ditt beslut den
9 december). Storleken på `uint` är känd vid kompileringen, så på en 64-bitars
dator är `else`-grenen bevisligen omöjlig. Men samma källkod är rätt på en
32-bitars.

**Så länge:** inget fel för villkor som beror på `SizeOf`.
**Mitt förslag:** behåll det så. S3002 gäller bara det som är omöjligt på alla
mål. Skriv in det i `diagnostics.md` § 21.

### 14. Får man flytta ut ett element ur en fast array med konstant index?

```sec
let pair := [Open("a"), Open("b")]
Close(<-pair[0])
Use(pair[1])
```

`ownership.md` § 18 tillåter att en del flyttas ut när kompilatorn säkert kan
följa delen för sig. För fält gör den det. För en lokal fast array med ett
konstant index skulle den också kunna göra det. `collections.md` § 8.5 säger att
vanlig indexering aldrig flyttar ut ett element, men nämner inte ett uttryckligt
`<-`.

**Så länge:** fel, med rådet att flytta hela arrayen.
**Mitt förslag:** behåll felet i 0.1. Fält med namn passar bättre när delarna
har olika livslängd.

### 15. Vilka former ska `string.Concat` ha?

`operators.md` § 29.10 säger att `string.Concat` finns och fungerar som `+`, men
inte vilka argument den tar. Ingen annan regelbok säger det heller, så den är
inte byggd.

```sec
let a := try string.Concat("Hej ", name)
let b := try string.Concat(parts)        // string[]
```

**Så länge:** `string.Concat` finns inte. `+` och `$"..."` fungerar fullt ut.
**Mitt förslag:** bara en form, `string.Concat(parts: ref string[])`. Den gör
något som `+` inte kan: slår ihop ett antal delar som inte är känt i förväg, med
en enda allokering. För ett fast antal delar räcker `+`.

### 16. Räknar `decimal<inch>(värde)` om enheten, eller byter det bara etikett?

`units.md` säger två olika saker. § 30 säger att `T<U>(värde)` räknar om, både
med och utan `RoundingMode`:

```sec
let speed: decimal<rpm> := 100
let hz := try uint16<Hz>(speed, RoundingMode.Ceil)   // 100/60 blir 2
```

Men exemplet i § 31(3) räknar om för hand och skriver sedan samma form runt
resultatet:

```sec
fn rpm(hz: <Hz>) <rpm> {
    return decimal<rpm>(hz * 60)
}
```

`hz * 60` är fortfarande `<Hz>`. Räknar `decimal<rpm>(...)` om blir svaret 60
gånger för stort. Samma mönster finns på flera ställen i `sec/stdlib/unit`, till
exempel `decimal<Wh>(decimal(Joule) / 3600m)`.

**Så länge:** omvandlingen räknar alltid om (§ 30). Kan resultatet bli oexakt,
som sekunder till timmar, krävs `try`. Exemplet ovan ska då vara
`return decimal<rpm>(hz)`.
**Mitt förslag:** behåll det så. Annars betyder samma form olika saker beroende
på om den har ett `RoundingMode`. Rätta exemplet i § 31(3) och raderna i stdlib.

### 17. Ger `ref lista` en skiva av hela listan när parametern är `ref T[]`?

`collections.md` § 7.3 säger att en skiva alltid skapas uttryckligen, med
`ref lista[..]`. Men testerna i `sec/core` skriver kortformen, och kompilatorn
godtar den redan:

```sec
fn Sum(values: ref int[]) int { ... }

let list: int[] := ...
Sum(ref list[..])   // alltid tillåtet
Sum(ref list)       // samma sak?
```

`ref list` har typen `ref int[]`, och så skrivs även skivans typ (`types.md`
§ 30(4)). En fast array, `int[4]`, kräver fortfarande `[..]`.

**Så länge:** `ref list` ger en skiva av hela listan, precis som `ref list[..]`.
**Mitt förslag:** behåll det och skriv in det i § 7.3.

### 18. Får en decimaltyp med fast skala ta ett `RoundingMode`?

```sec
type Price decimal scale 2

let price := try Price(value, RoundingMode.NearestEven)   // 12.345 → 12.34?
```

Reglerna säger att avrundningen sker exakt en gång (`units.md` § 30(4)), men inte
att den då ska ske direkt till typens två decimaler.

**Så länge:** formen ger kompileringsfel, "not implemented yet". Utan fast skala
fungerar den: `decimal(value, RoundingMode.Floor)` behåller så många decimaler
som får plats, till exempel 1/3 → 0.3333333333333333333.
**Mitt förslag:** ja, avrunda en gång direkt till typens skala. Det är vad man
väntar sig av ett pris, och dubbel avrundning undviks.

### 19. Får en namngiven `bool` stå direkt i ett villkor?

```sec
type Flag bool

fn Run(f: Flag) {
    if f { ... }          // tillåtet?
    if bool(f) { ... }    // alltid tillåtet
}
```

`flowcontrol_if.md` säger att villkoret måste ha typen `bool`, och `Flag` är en
egen typ. Samma fråga gäller `!f`, `f && g` och `while f`.

**Så länge:** kontrollen godtar `if f`, men kompilatorn stannar vid översättningen.
`bool(f)` och `f == g` fungerar hela vägen.
**Mitt förslag:** tillåt det. En `Flag` har bara två värden, så inget kan
misstolkas, och `bool(f)` överallt tillför inget. Vill du vara strikt blir `if f`
i stället ett vanligt typfel.

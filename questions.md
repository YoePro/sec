# Frågor till ägaren

Mindre frågor som dykt upp under arbetet. Större semantiska beslut ligger
i `missing-decisions.yaml`. Varje fråga säger vad jag har gjort så länge, så
att inget arbete står stilla. Besvarade frågor tas bort.

## Öppna

### 1. Ska en typ med egen `free` ha ett standardvärde?

`type Handle struct { id: int }` med `impl Handle { free { … } }` räknas i dag
som en typ med standardvärde, eftersom alla fält har det. Då kan
`let mut h: Handle` eller ett utelämnat fält i en literal skapa ett värde som
aldrig öppnats men ändå körs genom `free`, till exempel fil 0.
`default_values.md` § 37(1) säger att resurstyper normalt saknar standardvärde.

**Så länge:** bara `init` är strängare. Ett fält som når en egen `free` måste
tilldelas i `init`, annars blir det S1311. Allt annat är oförändrat.
**Mitt förslag:** en typ med egen `free` saknar standardvärde om den inte
anger ett uttryckligen.

### 4. Vilken text ger `ToString()` för en typ utan egen metod?

`compiler_known_members.md` § 52.1(3) nämner en kanonisk text, men den är inte
definierad för structs, enums och andra värden utan egen `ToString`.

**Så länge:** generisk `value.ToString()` stannar med ett tydligt fel för dem.
**Fråga:** ska det finnas en standardtext, och hur ser den ut i så fall?

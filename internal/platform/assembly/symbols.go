package assembly

import (
	"fmt"
	"regexp"
	"strings"
)

// symbolOperands are the operands that can name a symbol. An AT&T operand
// marks its registers, so any other name is a symbol. The other assemblers
// have places for symbols.
// Rules: rules/platform/inline_assembly.md — §§ 78–79, 86.
func (c *checker) symbolOperands(name string, operands []string) []string {
	if len(operands) == 0 {
		return nil
	}
	last := operands[len(operands)-1]
	switch kind := c.flow(name, operands); {
	case kind == calls:
		return operands[len(operands)-1:]
	case kind == branches:
		return nil // checked as a jump
	case c.family() == x86:
		return operands
	}
	var found []string
	for _, operand := range operands {
		if match := relocation.FindStringSubmatch(operand); match != nil {
			found = append(found, match[1]+match[2])
		} else if value, literal := strings.CutPrefix(operand, "="); literal {
			found = append(found, value)
		}
	}
	address := matches(`^(adr|adrp|la|lla|la\..+)$`, name) || matches(`^(ldr[a-z]*|l[bhwd]u?)$`, name) && len(operands) == 2 && !strings.ContainsAny(last, "[(=:%#")
	if _, register := c.Register(strings.ToLower(last)); address && !register {
		found = append(found, last)
	}
	return found
}

// relocation matches :lo12:name, #:lower16:name and %pcrel_hi(name).
var relocation = regexp.MustCompile(`:[a-z0-9_]+:([^\]]+)|%[a-z_0-9]+\(([^)]*)\)`)

var symbolToken = regexp.MustCompile(`%[A-Za-z][A-Za-z0-9]*|\{[^}]*\}|@[A-Za-z0-9_]+|[A-Za-z0-9_.$\x{80}-\x{10FFFF}]+`)

// symbolIn is the first name in an operand that is neither a number, a
// register nor a local label.
func (c *checker) symbolIn(operand string) string {
	for _, token := range symbolToken.FindAllString(operand, -1) {
		token = strings.TrimLeft(token, "$")
		if token == "" || token == "." || strings.ContainsAny(token[:1], "%{@0123456789") || strings.HasPrefix(token, ".L") {
			continue
		}
		return token
	}
	return ""
}

// symbols reports names the compiler does not know, and local labels that the
// template does not define.
func (c *checker) symbols(index int, statement Statement, operand string) {
	at := statement.OperandOffset
	if symbol := c.symbolIn(operand); symbol != "" {
		if place := strings.Index(statement.Operands, symbol); place >= 0 {
			at += place
		}
		c.add(UndeclaredSymbol, at, len(symbol), fmt.Sprintf("%s names %s, which is hidden from the compiler", statement.Name, symbol), "The linker must learn from Sec what a program needs. Declare the function or static under symbols: and write its alias in braces.")
	}
	for _, token := range symbolToken.FindAllString(operand, -1) {
		if token = strings.TrimLeft(token, "$"); !local(token) || c.localTarget(index, token) || c.assigned(token) {
			continue
		}
		c.add(ControlFlow, at, len(token), fmt.Sprintf("%s uses label %s, which this asm does not define in that direction", statement.Name, token), "Define the label in the same template.")
	}
}

// assigned says whether the template gives a local name a value.
func (c *checker) assigned(name string) bool {
	for _, statement := range c.Statements {
		if operands := splitOperands(statement.Operands); (statement.Name == ".set" || statement.Name == ".equ") && len(operands) != 0 && operands[0] == name {
			return true
		}
	}
	return false
}

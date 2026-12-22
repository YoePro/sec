package abi

// RegisterUse is a run of abstract argument resources of one class. Indexes
// start at zero for every class and never name a machine register.
// Rules: rules/platform/abi.md — §§10,25; package25 §§12,23.
type RegisterUse struct {
	Class MachineClass
	First uint32
	Count uint32
}

// StackUse is one outgoing stack area, relative to the first stack argument.
// Rules: rules/platform/abi.md — §26; package25 §24.
type StackUse struct {
	OffsetBytes    uint64
	SizeBytes      uint64
	AlignmentBytes uint64
}

// Assignment is the final placement of one transported value. A value the
// model may split has both registers and stack; an ignored one has neither.
// Rules: rules/platform/abi.md — §§25–26; package25 §§23–24.
type Assignment struct {
	Registers []RegisterUse
	Stack     *StackUse
}

func (assignment Assignment) clone() Assignment {
	assignment.Registers = append([]RegisterUse(nil), assignment.Registers...)
	if assignment.Stack != nil {
		stack := *assignment.Stack
		assignment.Stack = &stack
	}
	return assignment
}

// assigner is the resource state of one call under one model.
type assigner struct {
	model physicalModel
	// integers is the next general register; vfp the used 32-bit VFP units of
	// AAPCS32, which back-fills until a floating value reaches the stack.
	integers, floats uint32
	vfp              [16]bool
	vfpClosed        bool
	stack            uint64
	floatRegisters   uint32
	overflow         bool
}

// push reserves an outgoing stack area with checked arithmetic.
// Rules: rules/platform/abi.md — §26; package25 §24.
func (a *assigner) push(size, alignment uint64) *StackUse {
	slot := a.model.word
	if a.model.algorithm == algorithmAAPCS32 {
		slot = 4
	}
	if !a.model.naturalStack {
		alignment = max(alignment, slot)
	}
	alignment = max(alignment, 1)
	offset, ok := alignUp(a.stack, alignment)
	next := offset + size
	if !a.model.naturalStack && ok && next >= offset {
		next, ok = alignUp(next, slot)
	}
	if !ok || next < offset {
		a.overflow = true
		return &StackUse{SizeBytes: size, AlignmentBytes: alignment}
	}
	a.stack = next
	return &StackUse{OffsetBytes: offset, SizeBytes: size, AlignmentBytes: alignment}
}

// alignUp rounds value up to a power of two and reports overflow.
func alignUp(value, alignment uint64) (uint64, bool) {
	rounded := (value + alignment - 1) &^ (alignment - 1)
	return rounded, rounded >= value
}

// address assigns one pointer-sized value.
func (a *assigner) address() Assignment {
	return a.words(1, a.model.word, a.model.word, false)
}

// words assigns count general registers, or stack when they do not fit; split
// lets the value start in registers and continue on the stack.
func (a *assigner) words(count uint32, size, alignment uint64, split bool) Assignment {
	if a.model.algorithm == algorithmWasm {
		first := a.integers
		a.integers += count
		return Assignment{Registers: []RegisterUse{{Class: IntegerClass, First: first, Count: count}}}
	}
	if a.integers+count <= a.model.integers {
		first := a.integers
		a.take(count)
		return Assignment{Registers: []RegisterUse{{Class: IntegerClass, First: first, Count: count}}}
	}
	if split && a.integers < a.model.integers {
		available := a.model.integers - a.integers
		used := Assignment{Registers: []RegisterUse{{Class: IntegerClass, First: a.integers, Count: available}}}
		a.integers = a.model.integers
		used.Stack = a.push(size-uint64(available)*a.model.word, a.model.word)
		return used
	}
	switch a.model.algorithm {
	case algorithmAAPCS64, algorithmAAPCS32, algorithmRISCV:
		// The first value that does not fit closes the registers.
		a.integers = a.model.integers
	}
	return Assignment{Stack: a.push(size, alignment)}
}

func (a *assigner) take(count uint32) {
	a.integers += count
	if a.model.sharedSlots {
		a.floats = a.integers
	}
}

// singles assigns floating registers for equal members of one value.
func (a *assigner) singles(count uint32, member, size, alignment uint64) Assignment {
	switch {
	case a.model.algorithm == algorithmWasm:
		first := a.integers
		a.integers += count
		return Assignment{Registers: []RegisterUse{{Class: FloatingClass, First: first, Count: count}}}
	case a.model.algorithm == algorithmAAPCS32:
		units := uint32(member / 4)
		need := units * count
		for first := uint32(0); !a.vfpClosed && first+need <= a.model.floats; first += units {
			free := true
			for unit := first; unit < first+need; unit++ {
				free = free && !a.vfp[unit]
			}
			if !free {
				continue
			}
			for unit := first; unit < first+need; unit++ {
				a.vfp[unit] = true
			}
			return Assignment{Registers: []RegisterUse{{Class: FloatingClass, First: first, Count: need}}}
		}
		a.vfpClosed = true
	case a.floats+count <= a.model.floats:
		first := a.floats
		a.floats += count
		a.floatRegisters += count
		if a.model.sharedSlots {
			a.integers = a.floats
		}
		return Assignment{Registers: []RegisterUse{{Class: FloatingClass, First: first, Count: count}}}
	case a.model.algorithm == algorithmAAPCS64:
		a.floats = a.model.floats
	}
	return Assignment{Stack: a.push(size, alignment)}
}

// value places one classified argument and returns the record in force, which
// is the alternative when the model reclassifies after register exhaustion.
// Rules: rules/platform/abi.md — §§25–26; package25 §§23–24,35.
func (a *assigner) value(classification Classification) (ABIArgInfo, Assignment, error) {
	spec, err := classification.primary.Snapshot()
	if err != nil {
		return ABIArgInfo{}, Assignment{}, err
	}
	switch spec.Kind {
	case Ignore:
		return classification.primary, Assignment{}, nil
	case Indirect:
		if spec.Position.Kind == VarArgPosition && a.model.variadicStack {
			return classification.primary, Assignment{Stack: a.push(a.model.word, a.model.word)}, nil
		}
		return classification.primary, a.address(), nil
	}
	if alternative, ok := classification.Alternative(); ok && !a.fits(spec.Parts) {
		return a.value(Classification{primary: alternative})
	}
	return classification.primary, a.direct(spec), nil
}

// fits reports whether every part finds a register of its class.
func (a *assigner) fits(parts []ABIValuePartSpec) bool {
	integers, floats := uint32(0), uint32(0)
	for _, part := range parts {
		if part.Class == FloatingClass {
			floats++
		} else {
			integers++
		}
	}
	return a.integers+integers <= a.model.integers && a.floats+floats <= a.model.floats
}

func (a *assigner) direct(spec ABIArgSpec) Assignment {
	size, floats, memory := uint64(0), uint32(0), false
	for _, part := range spec.Parts {
		size = max(size, (part.OffsetBits+part.WidthBits)/8)
		if part.Class == FloatingClass {
			floats++
		}
		memory = memory || part.Class == MemoryClass
	}
	alignment := spec.AlignmentBytes
	if spec.Position.Kind == VarArgPosition && a.model.variadicStack {
		return Assignment{Stack: a.push(size, max(alignment, a.model.word))}
	}
	if a.model.naturalStack && floats == 0 && alignment >= a.model.word {
		// A general-register composite keeps whole words on a packed stack.
		size, _ = alignUp(size, a.model.word)
	}
	registers := uint32((size + a.model.word - 1) / a.model.word)
	switch {
	case memory && a.model.algorithm == algorithmAAPCS32:
		a.pair(alignment)
		return a.words(registers, size, alignment, a.stack == 0)
	case memory:
		return Assignment{Stack: a.push(size, alignment)}
	case floats == uint32(len(spec.Parts)) && floats == 1:
		return a.singles(1, spec.Parts[0].WidthBits/8, size, alignment)
	case floats == uint32(len(spec.Parts)) && a.model.algorithm != algorithmSysV && a.model.algorithm != algorithmRISCV:
		return a.singles(floats, spec.Parts[0].WidthBits/8, size, alignment)
	case floats != 0 || a.model.algorithm == algorithmSysV:
		// Every part fits (value checked it, or it is a single part).
		if len(spec.Parts) == 1 {
			return a.words(1, size, alignment, false)
		}
		var used Assignment
		for _, part := range spec.Parts {
			var one Assignment
			if part.Class == FloatingClass {
				one = a.singles(1, part.WidthBits/8, part.WidthBits/8, part.AlignmentBytes)
			} else {
				one = a.words(1, a.model.word, a.model.word, false)
			}
			used.Registers = append(used.Registers, one.Registers...)
		}
		return used
	}
	if a.model.algorithm == algorithmRISCV && spec.Position.Kind == VarArgPosition || a.model.evenPairs {
		a.pair(alignment)
	}
	split := a.model.algorithm == algorithmRISCV || a.model.algorithm == algorithmAAPCS32 && a.stack == 0 && (len(spec.Parts) > 1 || registers > 2)
	return a.words(registers, size, alignment, split)
}

// pair starts a two-word aligned value at an even register.
func (a *assigner) pair(alignment uint64) {
	if a.integers < a.model.integers && alignment >= 2*a.model.word {
		a.integers += a.integers % 2
	}
}

package semantic

// discardedSliceReference reads authoritative Arena Ok-unwrap metadata for an
// immediately discarded slice. A bodyless try returns that SSA result directly;
// a locally handled try may forward it through a single-incoming block argument.
// This neither reconstructs Sema origins nor attaches facts to joined holders.
// Multiple incoming alternatives and cycles require the existing holder-read
// contract and are deliberately not inferred here.
// Rules: rules/control-flow/discard.md — §§9,36;
// rules/mlir/packages/sec-mlir-dialect_package15.md — §§101–102;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§35,151.
func (fb *functionBuilder) discardedSliceReference(value ValueID, visited map[ValueID]bool) *ReferenceMetadata {
	if visited[value] {
		return nil
	}
	visited[value] = true
	for _, block := range fb.fn.Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpResultUnwrapOk && len(op.Results) == 1 && op.Results[0].ID == value {
				return cloneReferenceMetadata(op.Reference)
			}
		}
		for index, parameter := range block.Parameters {
			if parameter.ID != value {
				continue
			}
			var source ValueID
			incoming := 0
			for _, predecessor := range fb.fn.Blocks {
				for _, op := range predecessor.Operations {
					for _, edge := range op.Successors {
						if edge.Block == block.ID {
							if len(edge.Arguments) <= index {
								return nil
							}
							source = edge.Arguments[index]
							incoming++
						}
					}
				}
			}
			if incoming != 1 {
				return nil
			}
			return fb.discardedSliceReference(source, visited)
		}
	}
	return nil
}

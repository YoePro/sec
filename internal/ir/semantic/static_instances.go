package semantic

// staticInstanceIdentity is the first Place root and storage identity of the
// statics that belong to one concrete instance of a generic declaration.
// Sema numbers bindings from one, far below it.
const staticInstanceIdentity = 1 << 30

// separateStaticInstances gives the Places and references of every static
// owned by a concrete generic instance that instance's own root and storage
// identity. Sema has one identity for the template's declaration, so all
// instances overlap for its borrow checks; here they are distinct locations.
//
// Rules:
//   - rules/declarations/static.md — § 14
//   - rules/mlir/packages/sec-mlir-dialect_package15.md — §§ 10, 64
func (b *builder) separateStaticInstances() error {
	instances := map[StaticID]bool{}
	for instance, id := range b.statics.ids {
		if instance.owner != "" {
			instances[id] = true
		}
	}
	if len(instances) == 0 {
		return nil
	}
	for _, function := range b.module.Functions {
		roots := map[ValueID]StaticID{}
		storages := map[uint32]StaticID{}
		mixed := map[uint32]bool{}
		visitOperations(function.Blocks, func(op *Operation) {
			owner, projected := StaticID(0), false
			if op.Kind == OpPlaceStaticRoot && instances[op.Static] {
				owner = op.Static
			} else if len(op.Operands) != 0 {
				owner, projected = roots[op.Operands[0]]
			}
			if owner == 0 || op.Place == nil {
				return
			}
			if !projected {
				if known, seen := storages[op.Place.Storage]; seen && known != owner {
					mixed[op.Place.Storage] = true
				}
				storages[op.Place.Storage] = owner
			}
			facts := *op.Place
			facts.Root, facts.Storage = staticInstanceIdentity+uint32(owner), staticInstanceIdentity+uint32(owner)
			op.Place = &facts
			for _, result := range op.Results {
				roots[result.ID] = owner
			}
		})
		if len(storages) == 0 {
			continue
		}
		var failure error
		visitOperations(function.Blocks, func(op *Operation) {
			if op.Reference == nil || failure != nil {
				return
			}
			origins := append([]uint32(nil), op.Reference.OriginStorages...)
			for position, storage := range origins {
				if mixed[storage] {
					failure = &UnsupportedFeatureError{Feature: "references to the static storage of two instances of one generic declaration in one function", Package: b.maxPackage, Location: op.Location}
				}
				if owner, instance := storages[storage]; instance {
					origins[position] = staticInstanceIdentity + uint32(owner)
				}
			}
			facts := *op.Reference
			facts.OriginStorages = origins
			op.Reference = &facts
		})
		if failure != nil {
			return failure
		}
	}
	return nil
}

// visitOperations visits every operation of blocks and their regions.
// Rules: rules/compiler/semantic_ir.md — §§ 96-97.
func visitOperations(blocks []*Block, visit func(*Operation)) {
	for _, block := range blocks {
		for index := range block.Operations {
			visit(&block.Operations[index])
			if region := block.Operations[index].Region; region != nil {
				visitOperations(region.Blocks, visit)
			}
		}
	}
}

package md

// HashLocksChunks returns every hashlock of the one policy that strs carry, in
// tree order. Strings that are not one policy are an error.
func HashLocksChunks(strs []string) ([]*HashLock, error) {
	d, err := Reassemble(strs)
	if err != nil {
		return nil, err
	}
	return appendHashLocks(nil, d.tree), nil
}

// The walk keeps its own stack: a card at the depth cap must fit the device's
// (TestMaxDepthCardsFitTheStack).
func appendHashLocks(out []*HashLock, root node) []*HashLock {
	add := func(kind HashKind, digest []byte) {
		if h, ok := NewHashLock(kind, digest); ok {
			out = append(out, h)
		}
	}
	pending := []node{root}
	push := func(children []node) {
		for i := len(children) - 1; i >= 0; i-- {
			pending = append(pending, children[i])
		}
	}
	for len(pending) > 0 {
		n := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		switch b := n.body.(type) {
		case hash256Body:
			switch n.tag {
			case tagSha256:
				add(KindSha256, b[:])
			case tagHash256:
				add(KindHash256, b[:])
			}
		case hash160Body:
			// tagRawPkH carries the same body and is not a hashlock.
			switch n.tag {
			case tagRipemd160:
				add(KindRipemd160, b[:])
			case tagHash160:
				add(KindHash160, b[:])
			}
		case childrenBody:
			push(b.children)
		case variableBody:
			push(b.children)
		case trBody:
			if b.tree != nil {
				pending = append(pending, *b.tree)
			}
		}
	}
	return out
}

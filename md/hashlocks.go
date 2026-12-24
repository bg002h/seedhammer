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

func appendHashLocks(out []*HashLock, n node) []*HashLock {
	add := func(kind HashKind, digest []byte) {
		if h, ok := NewHashLock(kind, digest); ok {
			out = append(out, h)
		}
	}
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
		for _, c := range b.children {
			out = appendHashLocks(out, c)
		}
	case variableBody:
		for _, c := range b.children {
			out = appendHashLocks(out, c)
		}
	case trBody:
		if b.tree != nil {
			out = appendHashLocks(out, *b.tree)
		}
	}
	return out
}

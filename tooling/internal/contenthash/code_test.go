package contenthash

import "testing"

func mustCodeStructureDep(t *testing.T, source string) string {
	t.Helper()
	dep, ok := CodeStructureDep(source)
	if !ok {
		t.Fatalf("CodeStructureDep rejected valid Go source:\n%s", source)
	}
	return dep
}

func TestCodeStructureDepDistinguishesDeclarationKindsAndValues(t *testing.T) {
	dep := func(source string) string { return mustCodeStructureDep(t, source) }

	base := dep("package p\n\ntype X int\n")
	if other := dep("package p\n\nconst X int = 1\n"); other == base {
		t.Fatal("type and const declarations produced the same structural dependency")
	}
	if other := dep("package p\n\nvar X int\n"); other == base {
		t.Fatal("type and var declarations produced the same structural dependency")
	}
	if other := dep("package p\n\nconst X int = 1\n"); other == dep("package p\n\nvar X int = 1\n") {
		t.Fatal("const and var declarations produced the same structural dependency")
	}
	if other := dep("package p\n\nconst Mode = \"read\"\n"); other == dep("package p\n\nconst Mode = \"write\"\n") {
		t.Fatal("a constant value change left the structural dependency unchanged")
	}
	if other := dep("package p\n\nvar limit = 1\n"); other == dep("package p\n\nvar limit = 2\n") {
		t.Fatal("a variable value change left the structural dependency unchanged")
	}
	if dep("package p\n\nfunc Run() int { return 1 }\n") != dep("package p\n\nfunc Run() int { return 2 }\n") {
		t.Fatal("a function-body-only edit changed the structural dependency")
	}
}

func TestCodeStructureDepRejectsNonGoAndUnparseableInput(t *testing.T) {
	if _, ok := CodeStructureDep("not go source\n"); ok {
		t.Fatal("unparseable input produced a structural dependency")
	}
}

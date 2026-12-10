package kernel

import "testing"

func TestParseMCPDocumentNetworkDeclaration(t *testing.T) {
	base := "name: Web\ntransport: stdio\ncommand: polis\nargs: [web-mcp]\n"
	plain, err := ParseMCPDocument([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	if plain.Network != "none" {
		t.Fatalf("default network = %q, want none", plain.Network)
	}
	none, err := ParseMCPDocument([]byte(base + "network: none\n"))
	if err != nil {
		t.Fatal(err)
	}
	if none.DescriptorDigest != plain.DescriptorDigest {
		t.Fatal("explicit none must keep the existing digest")
	}
	external, err := ParseMCPDocument([]byte(base + "network: external\n"))
	if err != nil {
		t.Fatal(err)
	}
	if external.Network != "external" || external.DescriptorDigest == plain.DescriptorDigest {
		t.Fatalf("external declaration must be kept and change the digest: %+v", external)
	}
	if _, err := ParseMCPDocument([]byte(base + "network: internet\n")); err == nil {
		t.Fatal("unknown network value must be rejected")
	}
}

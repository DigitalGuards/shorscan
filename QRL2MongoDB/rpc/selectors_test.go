package rpc

import (
	"encoding/hex"
	"testing"

	"golang.org/x/crypto/sha3"
)

// keccak512Hex is the legacy Keccak-512 (original padding) that Hyperion
// 0.4.0 and the QRL 2.0 node use for selectors and event topics. NIST
// SHA3-512 (sha3.New512) gives different bytes.
func keccak512Hex(signature string) string {
	h := sha3.NewLegacyKeccak512()
	_, _ = h.Write([]byte(signature))
	return hex.EncodeToString(h.Sum(nil))
}

func selectorOf(signature string) string {
	return "0x" + keccak512Hex(signature)[:8]
}

func TestSelectorsAreKeccak512(t *testing.T) {
	cases := map[string]string{
		"name()":                     SIG_NAME,
		"symbol()":                   SIG_SYMBOL,
		"decimals()":                 SIG_DECIMALS,
		"balanceOf(address)":         SIG_BALANCE,
		"totalSupply()":              SIG_SUPPLY,
		"supportsInterface(bytes4)":  SIG_SUPPORTS_INTERFACE,
		"ownerOf(uint256)":           SIG_OWNER_OF,
		"balanceOf(address,uint256)": SIG_BALANCE_OF_1155,
		"tokenURI(uint256)":          SIG_TOKEN_URI,
		"uri(uint256)":               SIG_URI,
		"contractURI()":              SIG_CONTRACT_URI,
	}
	for signature, got := range cases {
		if want := selectorOf(signature); got != want {
			t.Errorf("%s: selector %s, want %s", signature, got, want)
		}
	}
	// Known answers published with Hyperion 0.4.0 and @theqrl/web3 6.0.0.
	for signature, want := range map[string]string{
		"Error(string)":  "0x2b24bd42",
		"Panic(uint512)": "0x137f82bd",
		"addr(bytes32)":  "0x7714d97b",
	} {
		if got := selectorOf(signature); got != want {
			t.Errorf("%s: Keccak-512 selector %s, want %s", signature, got, want)
		}
	}
}

func TestEventSignaturesAreKeccak512(t *testing.T) {
	cases := map[string]string{
		"Transfer(address,address,uint256)":                          TransferEventSignature,
		"TransferSingle(address,address,address,uint256,uint256)":    TransferSingleEventSignature,
		"TransferBatch(address,address,address,uint256[],uint256[])": TransferBatchEventSignature,
		"Approval(address,address,uint256)":                          ApprovalEventSignature,
		"ApprovalForAll(address,address,bool)":                       ApprovalForAllEventSignature,
	}
	for signature, got := range cases {
		if want := "0x" + keccak512Hex(signature); got != want {
			t.Errorf("%s: topic %s, want %s", signature, got, want)
		}
		if len(got) != 2+128 {
			t.Errorf("%s: topic is %d characters, want a 64-byte word", signature, len(got))
		}
	}
}

func TestInterfaceIDsAreSelectorXOR(t *testing.T) {
	xor := func(signatures ...string) [4]byte {
		var id [4]byte
		for _, signature := range signatures {
			raw, err := hex.DecodeString(keccak512Hex(signature)[:8])
			if err != nil {
				t.Fatal(err)
			}
			for i := range id {
				id[i] ^= raw[i]
			}
		}
		return id
	}
	cases := []struct {
		name string
		got  [4]byte
		want [4]byte
	}{
		{"ERC-721", InterfaceIDERC721, xor(
			"balanceOf(address)", "ownerOf(uint256)",
			"safeTransferFrom(address,address,uint256,bytes)",
			"safeTransferFrom(address,address,uint256)",
			"transferFrom(address,address,uint256)", "approve(address,uint256)",
			"setApprovalForAll(address,bool)", "getApproved(uint256)",
			"isApprovedForAll(address,address)",
		)},
		{"ERC-1155", InterfaceIDERC1155, xor(
			"safeTransferFrom(address,address,uint256,uint256,bytes)",
			"safeBatchTransferFrom(address,address,uint256[],uint256[],bytes)",
			"balanceOf(address,uint256)", "balanceOfBatch(address[],uint256[])",
			"setApprovalForAll(address,bool)", "isApprovedForAll(address,address)",
		)},
		{"ERC-721 metadata", InterfaceIDERC721Metadata, xor("name()", "symbol()", "tokenURI(uint256)")},
		{"ERC-1155 metadata URI", InterfaceIDERC1155Metadata, xor("uri(uint256)")},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s: interface id %x, want %x", tc.name, tc.got, tc.want)
		}
	}
}

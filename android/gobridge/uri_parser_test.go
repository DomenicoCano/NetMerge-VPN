package gobridge

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestParseShareInputAndBuildXrayConfigs(t *testing.T) {
	vlessReality := "vless://11111111-2222-3333-4444-555555555555@vpn.example.com:443?type=tcp&security=reality&pbk=PubKey123&fp=chrome&sni=yahoo.com&sid=abcd&flow=xtls-rprx-vision#Finland-Reality"
	trojanWS := "trojan://secretpass@tr.example.com:443?type=ws&security=tls&path=%2Fws&host=tr.example.com&sni=tr.example.com#Germany-Trojan"
	ssURI := "ss://YWVzLTI1Ni1nY206cGFzc3dvcmQxMjM=@ss.example.com:8388#NL-SS"
	vmessJSON := `{"v":"2","ps":"SG-VMess","add":"vm.example.com","port":"443","id":"aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee","aid":"0","net":"ws","tls":"tls","sni":"vm.example.com","host":"vm.example.com","path":"/vm"}`
	vmessURI := "vmess://" + base64.StdEncoding.EncodeToString([]byte(vmessJSON))

	subPlain := vlessReality + "\n" + trojanWS + "\n" + ssURI + "\n" + vmessURI
	subB64 := base64.StdEncoding.EncodeToString([]byte(subPlain))

	nodes, err := ParseShareInput(subB64)
	if err != nil {
		t.Fatalf("ParseShareInput failed: %v", err)
	}
	if len(nodes) != 4 {
		t.Fatalf("expected 4 nodes from subscription, got %d", len(nodes))
	}
	if nodes[0].Name != "Finland-Reality" || nodes[0].Host != "vpn.example.com" || nodes[0].Port != 443 {
		t.Fatalf("unexpected VLESS metadata: %+v", nodes[0])
	}
	if nodes[2].Protocol != "SS · aes-256-gcm" {
		t.Fatalf("unexpected SS protocol: %q", nodes[2].Protocol)
	}

	for _, n := range nodes {
		cfgBytes, err := BuildXrayConfigJSON(n.RawURI, "127.0.0.1", 10808)
		if err != nil {
			t.Fatalf("BuildXrayConfigJSON(%s) failed: %v", n.Name, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(cfgBytes, &doc); err != nil {
			t.Fatalf("invalid generated JSON for %s: %v", n.Name, err)
		}
		inbounds, _ := doc["inbounds"].([]any)
		if len(inbounds) != 1 {
			t.Fatalf("expected 1 loopback socks inbound, got %d", len(inbounds))
		}
		outbounds, _ := doc["outbounds"].([]any)
		if len(outbounds) < 1 {
			t.Fatalf("expected outbound for %s", n.Name)
		}
	}
}

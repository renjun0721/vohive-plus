package voice

import (
	"bytes"
	"fmt"
	"net"
	"reflect"
	"testing"

	"github.com/iniwex5/vowifi-go/internal/vowifi/voice/media"
)

func variantSDP(port int, payloads, attributes string) []byte {
	return []byte(fmt.Sprintf("v=0\r\nc=IN IP4 127.0.0.1\r\nm=audio %d RTP/AVP %s\r\n%s", port, payloads, attributes))
}

func TestCodecPTMappingReservesSelectedPayload(t *testing.T) {
	for _, name := range []string{"AMR", "AMR-WB"} {
		t.Run(name, func(t *testing.T) {
			rate := 8000
			if name == "AMR-WB" {
				rate = 16000
			}
			remote, _ := ParseSDP(variantSDP(30000, "96 97 98", fmt.Sprintf(
				"a=rtpmap:97 %s/%d\r\na=fmtp:97 octet-align=1\r\na=rtpmap:98 %s/%d\r\na=rtpmap:96 %s/%d\r\n", name, rate, name, rate, name, rate)))
			client, _ := ParseSDP(variantSDP(31000, "96", fmt.Sprintf("a=rtpmap:96 %s/%d\r\n", name, rate)))
			if got := codecPTMapping(remote, client); len(got) != 0 {
				t.Fatalf("selected PT96 must stay PT96; alternatives must not reverse-map into it: %v", got)
			}
		})
	}
}

func TestCodecPTMappingSeparatesAMRWireFormats(t *testing.T) {
	remote, _ := ParseSDP(variantSDP(30000, "96 97", "a=rtpmap:96 AMR/8000\r\na=rtpmap:97 AMR/8000\r\na=fmtp:97 octet-align=1\r\n"))
	client, _ := ParseSDP(variantSDP(31000, "114 102", "a=rtpmap:114 AMR/8000\r\na=fmtp:114 octet-align=1\r\na=rtpmap:102 AMR/8000\r\n"))
	if got, want := codecPTMapping(remote, client), (map[int]int{96: 102, 97: 114}); !reflect.DeepEqual(got, want) {
		t.Fatalf("AMR BE and OA must map separately: got %v want %v", got, want)
	}
}

func TestCodecPTMappingRejectsAMRFramingMismatch(t *testing.T) {
	for _, param := range []string{"octet-align", "crc", "robust-sorting", "interleaving"} {
		t.Run(param, func(t *testing.T) {
			remote, _ := ParseSDP(variantSDP(30000, "96", "a=rtpmap:96 AMR/8000\r\na=fmtp:96 "+param+"=1\r\n"))
			client, _ := ParseSDP(variantSDP(31000, "102", "a=rtpmap:102 AMR/8000\r\n"))
			if got := codecPTMapping(remote, client); len(got) != 0 {
				t.Fatalf("cannot relabel incompatible AMR framing: %v", got)
			}
		})
	}
}

func TestInboundAMRVariantOfferKeepsActualUplinkPayload(t *testing.T) {
	imsRelay, lanRelay, imsPeer, lanPeer := listenVoiceRTP(t), listenVoiceRTP(t), listenVoiceRTP(t), listenVoiceRTP(t)
	relay := media.NewRTPRelay(imsRelay, lanRelay)
	t.Cleanup(relay.Stop)
	if err := relay.SetRemoteAddr(imsPeer.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	if err := relay.SetClientAddr(lanPeer.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	remote, _ := ParseSDP(variantSDP(30000, "96 97", "a=rtpmap:96 AMR/8000\r\na=rtpmap:97 AMR/8000\r\na=fmtp:97 octet-align=1\r\n"))
	client, _ := ParseSDP(variantSDP(31000, "96", "a=rtpmap:96 AMR/8000\r\n"))
	applyRelayPTMapping(relay, codecPTMapping(remote, client))
	if err := relay.StartCurrent(); err != nil {
		t.Fatal(err)
	}
	packet := append([]byte{0x80, 96, 0, 1, 0, 0, 0, 160, 0, 0, 0, 9}, bytes.Repeat([]byte{0x5a}, 32)...)
	writeVoiceRTP(t, lanPeer, lanRelay.LocalAddr().(*net.UDPAddr), packet)
	got := readVoiceRTP(t, imsPeer)
	if !bytes.Equal(got, packet) {
		t.Fatalf("carrier must receive negotiated PT96 and unchanged AMR body: got %x want %x", got, packet)
	}
}

func TestAMRPayloadMappingReplacementClearsPreviousOffer(t *testing.T) {
	imsRelay, lanRelay, imsPeer, lanPeer := listenVoiceRTP(t), listenVoiceRTP(t), listenVoiceRTP(t), listenVoiceRTP(t)
	relay := media.NewRTPRelay(imsRelay, lanRelay)
	t.Cleanup(relay.Stop)
	if err := relay.SetRemoteAddr(imsPeer.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	if err := relay.SetClientAddr(lanPeer.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	relay.SetPTMapping(97, 96)
	applyRelayPTMapping(relay, map[int]int{})
	if err := relay.StartCurrent(); err != nil {
		t.Fatal(err)
	}
	packet := []byte{0x80, 96, 0, 1, 0, 0, 0, 160, 0, 0, 0, 9, 0xf3, 0xc0}
	writeVoiceRTP(t, lanPeer, lanRelay.LocalAddr().(*net.UDPAddr), packet)
	if got := readVoiceRTP(t, imsPeer); !bytes.Equal(got, packet) {
		t.Fatalf("stale reverse PT mapping survived answer: %x", got)
	}
}

func TestAMRPayloadVariantsRelayBothDirections(t *testing.T) {
	imsRelay, lanRelay, imsPeer, lanPeer := listenVoiceRTP(t), listenVoiceRTP(t), listenVoiceRTP(t), listenVoiceRTP(t)
	relay := media.NewRTPRelay(imsRelay, lanRelay)
	t.Cleanup(relay.Stop)
	if err := relay.SetRemoteAddr(imsPeer.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	if err := relay.SetClientAddr(lanPeer.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}
	remote, _ := ParseSDP(variantSDP(30000, "96 97", "a=rtpmap:96 AMR/8000\r\na=rtpmap:97 AMR/8000\r\na=fmtp:97 octet-align=1\r\n"))
	client, _ := ParseSDP(variantSDP(31000, "114 102", "a=rtpmap:114 AMR/8000\r\na=fmtp:114 octet-align=1\r\na=rtpmap:102 AMR/8000\r\n"))
	applyRelayPTMapping(relay, codecPTMapping(remote, client))
	if err := relay.StartCurrent(); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]byte{{102, 96}, {114, 97}} {
		packet := []byte{0x80, pair[0], 0, 1, 0, 0, 0, 160, 0, 0, 0, 9, 0xf3, 0xc0}
		want := append([]byte(nil), packet...)
		want[1] = pair[1]
		writeVoiceRTP(t, lanPeer, lanRelay.LocalAddr().(*net.UDPAddr), packet)
		if got := readVoiceRTP(t, imsPeer); !bytes.Equal(got, want) {
			t.Fatalf("uplink variant=%v got %x want %x", pair, got, want)
		}
		writeVoiceRTP(t, imsPeer, imsRelay.LocalAddr().(*net.UDPAddr), want)
		if got := readVoiceRTP(t, lanPeer); !bytes.Equal(got, packet) {
			t.Fatalf("downlink variant=%v got %x want %x", pair, got, packet)
		}
	}
}

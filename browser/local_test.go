package browser_test

import (
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jxsl13/twapi/v2/browser"
)

func requireLiveTeeworlds(t *testing.T) {
	t.Helper()
	if os.Getenv("TWAPI_LIVE_TESTS") != "1" {
		t.Skip("set TWAPI_LIVE_TESTS=1 to test against public Teeworlds servers")
	}
}

// startFixture runs a small Teeworlds server on loopback. A duplicate in the
// master list verifies that the client collects and deduplicates addresses.
func startFixture(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	address := conn.LocalAddr().String()
	addr := netip.MustParseAddrPort(address)
	ip := addr.Addr().As16()
	entry := binary.BigEndian.AppendUint16(ip[:], addr.Port())
	serverList := append(append([]byte(nil), entry...), entry...)
	info := browser.ServerInfo{Version: "0.7", Name: "local fixture", Map: "dm1", GameType: "DM"}
	infoPayload, err := info.MarshalBinary()
	if err != nil {
		conn.Close()
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var buf [1500]byte
		for {
			n, client, err := conn.ReadFromUDP(buf[:])
			if err != nil {
				return
			}
			var reply []byte
			if n == 519 {
				reply = make([]byte, 12)
				copy(reply[:7], buf[:7])
				reply[7] = 5
				binary.BigEndian.PutUint32(reply[8:], 42)
			} else if n >= 9 {
				header := string(buf[9:n])
				reply = append([]byte(nil), buf[:9]...)
				switch {
				case strings.HasPrefix(header, browser.RequestServerCount):
					reply = append(append(reply, browser.SendServerCount...), 2)
				case strings.HasPrefix(header, browser.RequestServerList):
					reply = append(append(reply, browser.SendServerList...), serverList...)
				case strings.HasPrefix(header, browser.RequestInfo):
					reply = append(append(reply, browser.SendInfo...), infoPayload...)
				default:
					continue
				}
			} else {
				continue
			}
			_, _ = conn.WriteToUDP(reply, client)
		}
	}()
	t.Cleanup(func() {
		conn.Close()
		<-done
	})
	return address
}

func TestClientWithLocalServer(t *testing.T) {
	address := startFixture(t)
	c, err := browser.NewClient(address)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadTimeout(time.Second)
	token, err := c.GetToken()
	if err != nil {
		t.Fatal(err)
	}
	cached, err := c.GetToken()
	if err != nil || cached != token || token.ServerToken != 42 {
		t.Fatalf("cached token = %v, error = %v; first token = %v", cached, err, token)
	}
	if count, err := c.GetServerCount(); err != nil || count != 2 {
		t.Fatalf("server count = %d, error = %v", count, err)
	}
	if addresses, err := c.GetServerAddresses(); err != nil || len(addresses) != 1 || addresses[0].String() != address {
		t.Fatalf("server addresses = %v, error = %v; want [%s]", addresses, err, address)
	}
	if info, err := c.GetServerInfo(); err != nil || info.Name != "local fixture" || info.Address != address {
		t.Fatalf("server info = %+v, error = %v", info, err)
	}
	if infos, err := browser.GetServerInfosOf(address); err != nil || len(infos) != 1 || infos[0].Name != "local fixture" {
		t.Fatalf("server infos = %+v, error = %v", infos, err)
	}
}

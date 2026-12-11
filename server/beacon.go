package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"time"
)

const (
	beaconPort  = 8766
	beaconEvery = 3 * time.Second
)

// beacon tells phones on the LAN where this PC is. It carries no secret: phones ignore
// any pcId they are not paired with.
func beacon(self identity, httpPort int) {
	for {
		// "now" lets the phone correct its clock offset, so signed timestamps stay within maxClockSkew.
		msg, _ := json.Marshal(map[string]any{
			"deck": 1, "pcId": self.PCID, "name": self.Name, "port": httpPort, "now": time.Now().UnixMilli(),
		})
		for _, addr := range broadcastAddrs() {
			conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: addr, Port: beaconPort})
			if err != nil {
				continue
			}
			_, _ = conn.Write(msg)
			_ = conn.Close()
		}
		time.Sleep(beaconEvery)
	}
}

// directAddrs lists base URLs a paired phone can call without a beacon (LAN and Tailscale IPs).
func directAddrs(httpPort int) []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	out := []string{}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || !isPrivateIP(n.IP) {
				continue
			}
			url := fmt.Sprintf("http://%s:%d", n.IP.To4(), httpPort)
			if tailnet.Contains(n.IP) {
				out = append([]string{url}, out...) // Tailscale first: it works from any network
			} else {
				out = append(out, url)
			}
		}
	}
	return out
}

// broadcastAddrs returns the directed broadcast address of every private IPv4 network the PC is on.
func broadcastAddrs() []net.IP {
	ifaces, err := net.Interfaces()
	if err != nil {
		log.Printf("beacon: %v", err)
		return nil
	}
	var out []net.IP
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagBroadcast == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || !n.IP.IsPrivate() {
				continue
			}
			ip, mask := n.IP.To4(), n.Mask
			if len(mask) == net.IPv6len {
				mask = mask[12:]
			}
			b := make(net.IP, 4)
			for i := range b {
				b[i] = ip[i] | ^mask[i]
			}
			out = append(out, b)
		}
	}
	return out
}

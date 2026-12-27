package main

// The homelab panel on the front page: the machines on my home network and
// what runs on each, drawn as a tree. This is published on the internet, so
// it names machines and software only: no IP addresses, no internal
// hostnames, and nothing that isn't meant to be mentioned.

// LabNode is a machine (or VM) and what runs on it.
type LabNode struct {
	Name    string
	Kind    string // what it is, shown next to the name
	Summary string
	// Instance is the Prometheus "instance" label of the node's exporter,
	// for its live readings and up/down state. Empty when it has none.
	Instance string
	Apps     []LabApp
	Children []LabNode
}

// Probe is the instance whose "up" decides the node's state: its own, or,
// for a host without an exporter, that of the first VM on it that has one.
func (n LabNode) Probe() string {
	if n.Instance != "" {
		return n.Instance
	}
	for _, c := range n.Children {
		if p := c.Probe(); p != "" {
			return p
		}
	}
	return ""
}

type LabApp struct {
	Name    string
	Summary string
}

var homelab = []LabNode{
	{
		Name:    "pve1",
		Kind:    "Proxmox VE 9.3",
		Summary: "An old laptop (Core i7-6500U, 16 GB) running VMs.",
		Children: []LabNode{
			{
				Name:     "k3s1",
				Kind:     "Kubernetes VM",
				Summary:  "A single-node k3s cluster. Everything on it is deployed from a Git repository with Flux.",
				Instance: "k3s1",
				Apps: []LabApp{
					{"forgejo", "Git hosting, at git.evenbom.se"},
					{"uptime-kuma", "Uptime checks for everything on this page"},
					{"homepage", "Start page for the home network"},
					{"whisper, piper", "Speech-to-text and text-to-speech for voice control at home"},
				},
			},
		},
	},
	{
		Name:     "martin-rpi",
		Kind:     "Raspberry Pi 5",
		Summary:  "4 GB, Docker Compose. Watchtower deploys new images from Docker Hub.",
		Instance: "martin-rpi",
		Apps: []LabApp{
			{"evenbom.se, hinna, archreg, ai-prices", "The services above, except Forgejo"},
			{"cloudflared", "The Cloudflare tunnel every *.evenbom.se address comes in through"},
			{"pi-hole", "DNS and DHCP for the home network"},
			{"prometheus, grafana", "Metrics from both machines, including the numbers here"},
		},
	},
}

// LabRow is one line of the tree as drawn. Guides are the tree lines in
// front of it, one per depth level: "pipe" (│), "tee" (├──), "elbow"
// (└──) or "blank".
type LabRow struct {
	Guides   []string
	Node     *LabNode // set for a machine row
	App      *LabApp  // set for an app row
	Readings bool     // the live readings line under a machine
}

// homelabRows is the tree as drawn; it never changes while the server runs.
var homelabRows = flattenHomelab(homelab)

// flattenHomelab turns the tree into rows, top to bottom.
func flattenHomelab(roots []LabNode) []LabRow {
	var rows []LabRow
	var walk func(nodes []LabNode, prefix []string, root bool)
	walk = func(nodes []LabNode, prefix []string, root bool) {
		for i := range nodes {
			n := &nodes[i]
			guides, cont := prefix, prefix
			if !root {
				guides, cont = branch(prefix, i == len(nodes)-1)
			}
			rows = append(rows, LabRow{Guides: guides, Node: n})

			if n.Instance != "" {
				next := "blank"
				if len(n.Apps)+len(n.Children) > 0 {
					next = "pipe"
				}
				rows = append(rows, LabRow{Guides: with(cont, next), Node: n, Readings: true})
			}

			for j := range n.Apps {
				g, _ := branch(cont, j == len(n.Apps)-1 && len(n.Children) == 0)
				rows = append(rows, LabRow{Guides: g, App: &n.Apps[j]})
			}
			walk(n.Children, cont, false)
		}
	}
	walk(roots, nil, true)
	return rows
}

// branch returns the guides for an entry under prefix (├── or, for the last
// one, └──) and the prefix for what hangs below it (│ or blank).
func branch(prefix []string, last bool) (guides, cont []string) {
	if last {
		return with(prefix, "elbow"), with(prefix, "blank")
	}
	return with(prefix, "tee"), with(prefix, "pipe")
}

func with(prefix []string, s string) []string {
	out := make([]string, len(prefix), len(prefix)+1)
	copy(out, prefix)
	return append(out, s)
}

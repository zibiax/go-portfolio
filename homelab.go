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
	// for its live readings. Empty when it has none.
	Instance string
	// Probe is the instance whose "up" decides this node's state. A host
	// without its own exporter is up when a VM on it answers.
	Probe    string
	Apps     []LabApp
	Children []LabNode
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
		Probe:   "k3s1",
		Children: []LabNode{
			{
				Name:     "k3s1",
				Kind:     "Kubernetes VM",
				Summary:  "A single-node k3s cluster. Everything on it is deployed from a Git repository with Flux.",
				Instance: "k3s1",
				Probe:    "k3s1",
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
		Probe:    "martin-rpi",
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

// homelabRows flattens the tree into rows, top to bottom.
func homelabRows() []LabRow {
	var rows []LabRow
	var walk func(nodes []LabNode, prefix []string, root bool)
	walk = func(nodes []LabNode, prefix []string, root bool) {
		for i := range nodes {
			n := &nodes[i]
			last := i == len(nodes)-1

			guides := prefix
			cont := prefix
			if !root {
				guides = with(prefix, map[bool]string{true: "elbow", false: "tee"}[last])
				cont = with(prefix, map[bool]string{true: "blank", false: "pipe"}[last])
			}
			rows = append(rows, LabRow{Guides: guides, Node: n})

			below := len(n.Apps)+len(n.Children) > 0
			if n.Instance != "" {
				g := cont
				if below {
					g = with(cont, "pipe")
				} else {
					g = with(cont, "blank")
				}
				rows = append(rows, LabRow{Guides: g, Node: n, Readings: true})
			}

			for j := range n.Apps {
				lastApp := j == len(n.Apps)-1 && len(n.Children) == 0
				rows = append(rows, LabRow{
					Guides: with(cont, map[bool]string{true: "elbow", false: "tee"}[lastApp]),
					App:    &n.Apps[j],
				})
			}
			walk(n.Children, cont, false)
		}
	}
	walk(homelab, nil, true)
	return rows
}

func with(prefix []string, s string) []string {
	out := make([]string, len(prefix), len(prefix)+1)
	copy(out, prefix)
	return append(out, s)
}

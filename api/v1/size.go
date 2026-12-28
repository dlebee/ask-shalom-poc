package v1

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

// Size is how big an agent is. In a request an empty field means "leave it as it is".
type Size struct {
	CPU    string `json:"cpu,omitempty"`    // CPUs: 2, 0.5, 500m
	Memory string `json:"memory,omitempty"` // 4Gi
	Disk   string `json:"disk,omitempty"`   // the workspace: 20Gi
}

func (s Size) String() string {
	var p []string
	if s.CPU != "" {
		p = append(p, s.CPU+" CPU")
	}
	if s.Memory != "" {
		p = append(p, s.Memory+" memory")
	}
	if s.Disk != "" {
		p = append(p, s.Disk+" disk")
	}
	return strings.Join(p, ", ")
}

// Or fills what s leaves empty from d.
func (s Size) Or(d Size) Size {
	if s.CPU == "" {
		s.CPU = d.CPU
	}
	if s.Memory == "" {
		s.Memory = d.Memory
	}
	if s.Disk == "" {
		s.Disk = d.Disk
	}
	return s
}

var (
	cpuRE   = regexp.MustCompile(`(?i)^([0-9]+(?:\.[0-9]{1,3})?)\s*(m|v?cpus?|cores?)?$`)
	bytesRE = regexp.MustCompile(`(?i)^([0-9]+)\s*(m|mb|mi|mib|g|gb|gi|gib|t|tb|ti|tib)?$`)
)

// Clean writes a size the one way the targets read it, from what a person or a model says: "8 GB",
// "8g" and "8" (of memory or disk) are 8Gi, "4 cores" is 4.
func (s Size) Clean() (Size, error) {
	var out Size
	if t := strings.TrimSpace(s.CPU); t != "" {
		m := cpuRE.FindStringSubmatch(t)
		if m == nil || strings.Trim(m[1], "0.") == "" {
			return out, fmt.Errorf("cpu %q: want a number of CPUs, such as 2", s.CPU)
		}
		out.CPU = m[1]
		if m[2] == "m" {
			out.CPU += "m"
		}
	}
	var err error
	if out.Memory, err = cleanBytes("memory", s.Memory); err != nil {
		return out, err
	}
	out.Disk, err = cleanBytes("disk", s.Disk)
	return out, err
}

func cleanBytes(what, q string) (string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", nil
	}
	m := bytesRE.FindStringSubmatch(q)
	if m == nil || strings.Trim(m[1], "0") == "" {
		return "", fmt.Errorf("%s %q: want a size such as 8Gi", what, q)
	}
	unit := "G"
	if m[2] != "" {
		unit = strings.ToUpper(m[2][:1])
	}
	return strings.TrimLeft(m[1], "0") + unit + "i", nil
}

// Bytes is a cleaned memory or disk size in bytes; 0 when empty or not one.
func Bytes(q string) int64 {
	if len(q) < 3 {
		return 0
	}
	shift, ok := map[string]uint{"Mi": 20, "Gi": 30, "Ti": 40}[q[len(q)-2:]]
	n, good := new(big.Int).SetString(q[:len(q)-2], 10)
	if !ok || !good || !n.IsInt64() || n.Int64() > 1<<62>>shift {
		return 0
	}
	return n.Int64() << shift
}

// Size is what the spec asks for; empty fields are the target's defaults.
func (s AgentSpec) Size() Size {
	var z Size
	if s.Resources != nil {
		z.CPU, z.Memory = s.Resources.CPU, s.Resources.Memory
	}
	if s.Workspace != nil {
		z.Disk = s.Workspace.Size
	}
	return z
}

// SetSize puts the fields z has into the spec, cleaned.
func (s *AgentSpec) SetSize(z Size) error {
	z, err := z.Clean()
	if err != nil {
		return err
	}
	if z.CPU != "" || z.Memory != "" {
		r := Resources{}
		if s.Resources != nil {
			r = *s.Resources
		}
		n := Size{CPU: z.CPU, Memory: z.Memory}.Or(Size{CPU: r.CPU, Memory: r.Memory})
		s.Resources = &Resources{CPU: n.CPU, Memory: n.Memory}
	}
	if z.Disk != "" {
		w := Workspace{}
		if s.Workspace != nil {
			w = *s.Workspace
		}
		w.Size = z.Disk
		s.Workspace = &w
	}
	return nil
}

package e2b

import (
	"agentrally/orchestrator/internal/envd"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

type Runtime struct {
	Image            string                      `json:"image"`
	Command          []string                    `json:"command"`
	Args             []string                    `json:"args,omitempty"`
	Env              []core.EnvVar               `json:"env,omitempty"`
	Resources        core.ResourceRequirements   `json:"resources"`
	ReadinessProbe   *core.Probe                 `json:"readinessProbe"`
	RuntimeClassName string                      `json:"runtimeClassName,omitempty"`
	ImagePullSecrets []core.LocalObjectReference `json:"imagePullSecrets,omitempty"`
	Ports            []core.ContainerPort        `json:"ports,omitempty"`
}
type Security struct {
	Profile string `json:"profile"`
}
type Advertised struct {
	CPUCount   int `json:"cpuCount"`
	MemoryMB   int `json:"memoryMB"`
	DiskSizeMB int `json:"diskSizeMB"`
}
type Profile struct {
	ID         string      `json:"id"`
	Runtime    Runtime     `json:"runtime"`
	Security   Security    `json:"security"`
	Advertised Advertised  `json:"advertised"`
	Limits     envd.Limits `json:"limits"`
}

func hash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func strictJSON(r io.Reader, out any) error {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return errors.New("unexpected JSON content")
	}
	return nil
}
func LoadProfiles(path string) (map[string]Profile, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open E2B profiles")
	}
	defer f.Close()
	var file struct {
		Profiles []Profile `json:"profiles"`
	}
	if err = strictJSON(io.LimitReader(f, 1<<20), &file); err != nil {
		return nil, err
	}
	out := map[string]Profile{}
	for _, p := range file.Profiles {
		if err = p.Validate(); err != nil {
			return nil, err
		}
		if _, ok := out[p.ID]; ok {
			return nil, errors.New("duplicate E2B profile")
		}
		out[p.ID] = p
	}
	if len(out) == 0 {
		return nil, errors.New("no E2B profiles configured")
	}
	return out, nil
}

var digestImage = regexp.MustCompile(`^[^\s@]+@sha256:[0-9a-f]{64}$`)

func (p *Profile) Validate() error {
	if len(validation.IsDNS1123Label(p.ID)) != 0 || !digestImage.MatchString(p.Runtime.Image) || strings.Contains(p.Runtime.Image, "://") || strings.ContainsAny(p.Runtime.Image, "?#\\") || p.Security.Profile != "Restricted" || len(p.Runtime.Command) == 0 {
		return errors.New("profile requires DNS id, image digest, fixed command and Restricted security")
	}
	if err := p.Limits.Validate(); err != nil {
		return err
	}
	if p.Advertised.CPUCount < 1 || p.Advertised.MemoryMB < 1 || p.Advertised.DiskSizeMB < 1 {
		return errors.New("invalid advertised resources")
	}
	for _, name := range []core.ResourceName{core.ResourceCPU, core.ResourceMemory, core.ResourceEphemeralStorage} {
		req, ok := p.Runtime.Resources.Requests[name]
		limit, lok := p.Runtime.Resources.Limits[name]
		if !ok || !lok || req.Sign() <= 0 || limit.Sign() <= 0 || req.Cmp(limit) > 0 {
			return errors.New("profile requires finite CPU, memory and ephemeral-storage requests/limits")
		}
	}
	probe := p.Runtime.ReadinessProbe
	if probe == nil || probe.HTTPGet == nil || probe.Exec != nil || probe.TCPSocket != nil || probe.GRPC != nil || probe.HTTPGet.Path != "/health" || probe.HTTPGet.Port.IntValue() != 49983 || probe.HTTPGet.Host != "" || len(probe.HTTPGet.HTTPHeaders) > 0 || probe.HTTPGet.Scheme == core.URISchemeHTTPS {
		return errors.New("profile requires private HTTP /health readiness on 49983")
	}
	names := map[string]bool{}
	for _, v := range p.Runtime.Env {
		if v.ValueFrom != nil || !validEnvName(v.Name) || (strings.HasPrefix(v.Name, "AGENTRALLY_") || strings.HasPrefix(v.Name, "ARALLY_")) || names[v.Name] {
			return errors.New("profile environment must contain unique literal non-reserved values")
		}
		names[v.Name] = true
	}
	if p.Runtime.RuntimeClassName != "" && len(validation.IsDNS1123Subdomain(p.Runtime.RuntimeClassName)) != 0 {
		return errors.New("invalid runtime class")
	}
	for _, ref := range p.Runtime.ImagePullSecrets {
		if len(validation.IsDNS1123Subdomain(ref.Name)) != 0 {
			return errors.New("invalid image pull reference")
		}
	}
	if len(p.Runtime.Ports) > 1 {
		return errors.New("only the private envd port is supported")
	}
	if len(p.Runtime.Ports) == 1 {
		port := p.Runtime.Ports[0]
		if port.ContainerPort != 49983 || port.HostPort != 0 || port.HostIP != "" || port.Protocol != "" && port.Protocol != core.ProtocolTCP {
			return errors.New("only the private envd port is supported")
		}
	}
	p.Runtime.Ports = []core.ContainerPort{{Name: "envd", ContainerPort: 49983, Protocol: core.ProtocolTCP}}
	return nil
}
func validEnvName(v string) bool {
	return v != "" && !strings.ContainsAny(v, "=\x00") && len(validation.IsRelaxedEnvVarName(v)) == 0
}
func (p Profile) Snapshot() (json.RawMessage, string) {
	data, _ := json.Marshal(p)
	return data, hash(data)
}

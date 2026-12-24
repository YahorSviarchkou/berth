package docker

// Engine describes the Docker Engine Berth is connected to.
type Engine struct {
	Version       string `json:"version"`
	APIVersion    string `json:"apiVersion"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	Host          string `json:"host"`
	StorageDriver string `json:"storageDriver"`
}

// Port is one published or exposed container port.
type Port struct {
	IP          string `json:"ip"`
	PrivatePort uint16 `json:"privatePort"`
	PublicPort  uint16 `json:"publicPort"`
	Type        string `json:"type"`
}

// Container is one row of the containers list.
type Container struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Image   string `json:"image"`
	ImageID string `json:"imageId"`
	State   string `json:"state"`
	// Status is Docker's text such as "Up 5 minutes". Only the list has it:
	// in a ContainerDetail it is empty, and the frontend derives the text
	// from State, StartedAt and FinishedAt.
	Status  string            `json:"status"`
	Created int64             `json:"created"`
	Ports   []Port            `json:"ports"`
	Labels  map[string]string `json:"labels"`
}

// ImageSelection is an image the user confirmed to remove, with the tags the
// confirmation showed: none for an untagged one.
type ImageSelection struct {
	ID   string   `json:"id"`
	Tags []string `json:"tags"`
}

// EnvVar is one environment variable of a container. Secret marks values the
// UI hides until the user reveals them.
type EnvVar struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

// Mount is one volume, bind or tmpfs mount of a container.
type Mount struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	ReadOnly    bool   `json:"readOnly"`
}

// TmpfsMount is one tmpfs mount from the container's HostConfig: its path
// in the container and the mount options, such as "ro,size=64m".
type TmpfsMount struct {
	Target  string `json:"target"`
	Options string `json:"options"`
}

// ContainerDetail is the inspected state of one container for the details
// screen.
type ContainerDetail struct {
	Container
	StartedAt    string       `json:"startedAt"`
	FinishedAt   string       `json:"finishedAt"`
	ExitCode     int          `json:"exitCode"`
	RestartCount int          `json:"restartCount"`
	Command      string       `json:"command"`
	Env          []EnvVar     `json:"env"`
	Mounts       []Mount      `json:"mounts"`
	Tmpfs        []TmpfsMount `json:"tmpfs"`
	Networks     []string     `json:"networks"`
	// WorkingDir is the container's working directory, empty when the
	// image sets none.
	WorkingDir string `json:"workingDir"`
	// RootFS is the host path of the container's merged filesystem; empty
	// when the Engine does not expose one.
	RootFS string `json:"rootFs"`
	// RootFSNote says why RootFS is empty, or that the path is not on this
	// machine (Docker Desktop's VM); empty when RootFS is a plain host path.
	RootFSNote string `json:"rootFsNote"`
}

// Image is one row of the images list. UsedBy holds the names of containers
// created from the image.
type Image struct {
	ID          string            `json:"id"`
	Repository  string            `json:"repository"`
	Tag         string            `json:"tag"`
	RepoTags    []string          `json:"repoTags"`
	RepoDigests []string          `json:"repoDigests"`
	Created     int64             `json:"created"`
	Size        int64             `json:"size"`
	Labels      map[string]string `json:"labels"`
	Dangling    bool              `json:"dangling"`
	UsedBy      []string          `json:"usedBy"`
	Origin      Origin            `json:"-"`
}

// Origin is what the Engine itself recorded about where an image came from.
// Tagging the image does not change it.
type Origin struct {
	// Known is false when the Engine records no origins: with the graph
	// drivers (overlay2), and before API 1.54. Then only the repo digests
	// tell. With the containerd image store they do not: every tagged image
	// has one, an image built locally too.
	Known bool
	// Built says the image was built here, even when it was pushed since.
	Built bool
	// Pulled are the repositories the image was pulled from or pushed to,
	// by full name but without the registry's port.
	Pulled []string
}

// BuildCache is the disk space the build cache takes, in bytes. Size leaves
// out Shared, the layers that images hold as well and that count in their
// sizes; Unused is the part of Size that CleanBuildCache removes.
type BuildCache struct {
	Size   int64 `json:"size"`
	Unused int64 `json:"unused"`
	Shared int64 `json:"shared"`
}

// Volume is one row of the volumes list. UsedBy holds the names of
// containers that mount the volume.
type Volume struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Mountpoint string `json:"mountpoint"`
	Created    string `json:"created"`
	// Size is always -1 here: VolumeSizes measures volumes separately.
	Size      int64             `json:"size"`
	Labels    map[string]string `json:"labels"`
	Anonymous bool              `json:"anonymous"`
	UsedBy    []string          `json:"usedBy"`
}

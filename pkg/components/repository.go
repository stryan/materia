package components

type ComponentReader interface {
	Validate() error
	GetComponent(string) (*Component, error)
	GetResource(*Component, string) (Resource, error)
	ReadResource(Resource) (string, error)
	ListResources(*Component) ([]Resource, error)
	ComponentExists(string) (bool, error)
	ListComponentNames() ([]string, error)
	Clean() error
}

type ComponentWriter interface {
	Validate() error
	InstallComponent(string) error
	RemoveComponent(string) error
	UpdateComponent(string) error
	InstallResource(Resource, []byte) error
	RemoveResource(Resource) error
	PurgeComponent(*Component) error
	PurgeComponentByName(string) error
	Clean() error
}

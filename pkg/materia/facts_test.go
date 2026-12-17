package materia

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"primamateria.systems/materia/pkg/facts"
	"primamateria.systems/materia/pkg/manifests"
	"primamateria.systems/materia/pkg/mocks"
	"primamateria.systems/materia/pkg/repository"
)

func fakeOutput(t *testing.T, input executionOutput, out *repository.ManagedDir, index int) {
	t.Helper()
	content := bytes.NewBuffer([]byte{})
	require.Nil(t, toml.NewEncoder(content).Encode(input))
	name := "lastrun.toml"
	if index != 0 {
		name = fmt.Sprintf("lastrun-%v.toml", index)
	}
	require.Nil(t, out.Install(t.Context(), name, content.Bytes()))
}

func TestMateriaCollector_Collect(t *testing.T) {
	presentday := time.Date(1998, time.July, 6, 0, 0, 0, 0, time.UTC)
	cc := &MateriaConfigCollector{
		cfg: &MateriaConfig{
			Hostname: "ivy",
			Roles:    []string{"support"},
		},
	}
	base, err := facts.Collect(t.Context(), cc)
	require.Nil(t, err)
	tests := []struct {
		name string // description of this test case
		// Named input parameters for target function.
		accum   *facts.Facts
		setup   func() MateriaCollector
		want    MateriaFacts
		wantErr bool
	}{
		{
			name:  "invalid",
			accum: base,
			setup: func() MateriaCollector {
				return MateriaCollector{}
			},
			wantErr: true,
		},
		{
			name:  "empty",
			accum: base,
			setup: func() MateriaCollector {
				lister := mocks.NewMockHostManager(t)
				lister.EXPECT().ListInstalledComponents().Return([]string{}, nil)
				return MateriaCollector{
					manifest:   &manifests.MateriaManifest{},
					hostLister: lister,
				}
			},
			want:    MateriaFacts{Hostname: "ivy", Roles: []string{"support"}, InstalledComponents: []string{}, AssignedComponents: []string{}},
			wantErr: false,
		},
		{
			name:  "basic",
			accum: base,
			setup: func() MateriaCollector {
				lister := mocks.NewMockHostManager(t)
				lister.EXPECT().ListInstalledComponents().Return([]string{}, nil)
				return MateriaCollector{
					manifest: &manifests.MateriaManifest{
						Roles: map[string]manifests.Role{
							"support": {
								Components: []string{"healer"},
							},
						},
					},
					hostLister: lister,
				}
			},
			want:    MateriaFacts{Hostname: "ivy", Roles: []string{"support"}, InstalledComponents: []string{}, AssignedComponents: []string{"healer"}},
			wantErr: false,
		},
		{
			name:  "assigned and installed",
			accum: base,
			setup: func() MateriaCollector {
				lister := mocks.NewMockHostManager(t)
				lister.EXPECT().ListInstalledComponents().Return([]string{"gargoyle"}, nil)
				return MateriaCollector{
					manifest: &manifests.MateriaManifest{
						Hosts: map[string]manifests.Host{
							"ivy": {
								Components: []string{"gargoyle"},
								Roles:      []string{"support"},
							},
						},
						Roles: map[string]manifests.Role{
							"support": {
								Components: []string{"healer"},
							},
						},
					},
					hostLister: lister,
				}
			},
			want:    MateriaFacts{Hostname: "ivy", Roles: []string{"support"}, InstalledComponents: []string{"gargoyle"}, AssignedComponents: []string{"gargoyle", "healer"}},
			wantErr: false,
		},
		{
			name:  "output facts parse",
			accum: &facts.Facts{},
			setup: func() MateriaCollector {
				lister := mocks.NewMockHostManager(t)
				lister.EXPECT().ListInstalledComponents().Return([]string{}, nil)
				fakeOut, err := repository.NewManagedDir(t.TempDir(), 0o644)
				require.Nil(t, err)
				fakeOutput(t, executionOutput{
					EndRevision: "latest",
					Timestamp:   presentday,
				}, fakeOut, 0)
				return MateriaCollector{
					manifest:   &manifests.MateriaManifest{},
					hostLister: lister,
					OutputDir:  fakeOut,
				}
			},
			want: MateriaFacts{
				AssignedComponents:  []string{},
				InstalledComponents: []string{},
				LastRevision:        "latest",
				LastRun:             presentday.UTC().Format(time.RFC3339),
				LastRunSuccessful:   true,
			},
			wantErr: false,
		},
		{
			name:  "output facts failed",
			accum: &facts.Facts{},
			setup: func() MateriaCollector {
				lister := mocks.NewMockHostManager(t)
				lister.EXPECT().ListInstalledComponents().Return([]string{}, nil)
				fakeOut := mocks.NewMockoutputLister(t)
				out := executionOutput{
					Timestamp:      presentday,
					EndRevision:    "latest",
					TotalSteps:     1,
					CompletedSteps: 0,
				}
				outData, err := toml.Marshal(out)
				require.Nil(t, err)
				fakeOut.EXPECT().List(mock.Anything, "", "lastrun").Return([]string{"lastrun.toml"}, nil)
				fakeOut.EXPECT().Exists(mock.Anything, "lastrun.toml").Return(true, nil)
				fakeOut.EXPECT().Get(mock.Anything, "lastrun.toml").Return(outData, nil)
				return MateriaCollector{
					manifest:   &manifests.MateriaManifest{},
					hostLister: lister,
					OutputDir:  fakeOut,
				}
			},
			want: MateriaFacts{
				AssignedComponents:  []string{},
				InstalledComponents: []string{},
				LastRevision:        "latest",
				LastRun:             presentday.UTC().Format(time.RFC3339),
				LastRunSuccessful:   false,
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := tt.setup()
			if err := c.Validate(); err != nil {
				if tt.wantErr {
					return
				}
				require.Nil(t, err, "wanted a valid collector")
			}
			got, gotErr := c.Collect(t.Context(), tt.accum)
			if gotErr != nil {
				if !tt.wantErr {
					t.Errorf("Collect() failed: %v", gotErr)
				}
				return
			}
			if tt.wantErr {
				t.Fatal("Collect() succeeded unexpectedly")
			}
			mfacts, ok := got.(MateriaFacts)
			require.True(t, ok)
			require.EqualValues(t, tt.want, mfacts, "wanted %v got %v", tt.want, got)
		})
	}
}

func TestMateriaConfigCollector_Collect(t *testing.T) {
	tests := []struct {
		name string // description of this test case
		// Named input parameters for target function.
		accum   *facts.Facts
		input   *MateriaConfig
		want    MateriaConfigFacts
		wantErr bool
	}{
		{
			name:    "invalid",
			input:   nil,
			wantErr: true,
		},
		{
			name:    "empty",
			input:   &MateriaConfig{},
			want:    MateriaConfigFacts{},
			wantErr: false,
		},
		{
			name: "basic",
			input: &MateriaConfig{
				Hostname: "ivy",
				Roles:    []string{"support"},
			},
			want:    MateriaConfigFacts{Hostname: "ivy", Roles: []string{"support"}},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := MateriaConfigCollector{
				cfg: tt.input,
			}
			if err := c.Validate(); err != nil {
				if tt.wantErr {
					return
				}
				require.Nil(t, err, "wanted a valid collector")
			}
			got, gotErr := c.Collect(t.Context(), tt.accum)
			if gotErr != nil {
				if !tt.wantErr {
					t.Errorf("Collect() failed: %v", gotErr)
				}
				return
			}
			if tt.wantErr {
				t.Fatal("Collect() succeeded unexpectedly")
			}
			mfacts, ok := got.(MateriaConfigFacts)
			require.True(t, ok)
			require.EqualValues(t, tt.want, mfacts, "wanted %v got %v", tt.want, got)
		})
	}
}

# Goals being worked on
- [ ] import/export components over varlink IPC
- [ ] Increasing test coverage
- [ ] Server mode improvements
    - [ ] varlink API refinement
    - [x] better logging
    - [ ] standardize config names (`update_webhook` -> `update_endpoint`)
    - [x] Prometheus compatible logging option

# The Road to 1.0 (TBD)
- [ ] OpenBao as attributes engine, or some equivalent
- [ ] Improve Service manifest definitions
- [ ] Remote components refinement
- [ ] Add rootless integration tests
- [ ] Public varlink API
- [ ] Component Name-spacing
- [ ] `service` and other types of rollback settings
    - [ ] stabilization window
    - [ ] server mode retry limit?


# Other Potential future goals
- [ ] Use `TimeoutStartSec` and other unit-level information for service timeouts
- [ ] Signature verification on sources (git, oci)
- [ ] Component-level output directories/temporary directories
- [ ] Some type of in-repo per-host systemd override management
- [ ] Smarter rollback
- [ ] Slimmer container image
- [ ] [X-Materia] option in Quadlet files to embed e.g. Service information in the resource instead of in the Manifest
- [ ] Better `.kube` handling
- [ ] Check containers in pod health on update

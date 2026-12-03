# Technology Evaluation

## Objective

Identify the simplest architecture that provides transparent
network connectivity for Hyper-V Linux guests.

## Candidates

| Candidate | Approach | Status |
| --- | --- | --- |
| Native Hyper-V networking | Windows networking and NAT | Pending |
| gvisor-tap-vsock | Go-based userspace networking | Pending |
| wsl-vpnkit | WSL-specific integration reference | Pending |
| Custom Go connector | Integration of existing components | Pending |

### References

- [Hyper-V NAT networking](https://learn.microsoft.com/en-us/virtualization/hyper-v-on-windows/user-guide/setup-nat-network)
- [gvisor-tap-vsock](https://github.com/containers/gvisor-tap-vsock)
- [wsl-vpnkit](https://github.com/sakai135/wsl-vpnkit)
- [VPNKit](https://github.com/moby/vpnkit)

## Evaluation Criteria

- Application transparency.
- TCP, UDP, and DNS support.
- Implementation complexity and dependencies.
- Native Hyper-V compatibility.
- Wi-Fi, Ethernet, and VPN compatibility.
- Multi-VM support and isolation.
- Administrative requirements.
- Security and policy compliance.
- Recovery and maintainability.
- Upstream licensing and maintenance.

## Evaluation Process

1. Review existing implementations and documentation.
2. Identify reusable components and limitations.
3. Validate promising candidates in an authorized test environment.
4. Compare results against the evaluation criteria.
5. Select the simplest viable architecture.

## Results

No candidates have been formally evaluated yet.

## Decision

Pending evaluation.

The final architecture decision will be recorded
in [ADRs](adr/README.md).

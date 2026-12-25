# demo-website

The demo program website shows a reconciler with Kubernetes. The program turns
one object of the kind Website into labels, ConfigMaps and one Deployment.

| Field of Website | Effect |
|---|---|
| `tiers` | one label below `tier.example.org/` for each entry |
| `pages` | one ConfigMap for each entry |
| `image` | the image of the Deployment |
| `maintenance` | removes the Deployment while the value is true |

A person writes `website.go`, and reconciler-go writes every Go file with the
name `zz_generated`. The program controller-gen writes `config/crd` and
`config/rbac`.

The stage `demo-website` tests the program against a real API server of
Kubernetes with the generated access rights.

package host

import "errors"

var errProductionConfigurationChanged = errors.New(
	"host preflight: production configuration changed",
)

// revalidateProductionConfiguration checks whether the
// configuration still matches the qualified preflight content.
func revalidateProductionConfiguration(
	preflight hostPreflight,
) error {
	_, digest, err := loadProductionConfigurationWithDigest(
		preflight.productionConfigPath,
	)
	if err != nil {
		return err
	}

	if digest != preflight.configurationDigest {
		return errProductionConfigurationChanged
	}

	return nil
}

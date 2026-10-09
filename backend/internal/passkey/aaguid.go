package passkey

import "github.com/google/uuid"

// providerByAAGUID maps authenticator AAGUIDs to the passkey provider shown in
// the sign-in methods list. Subset of the community list
// (github.com/passkeydeveloper/passkey-authenticator-aaguids); unknown
// authenticators fall back to the plain name.
var providerByAAGUID = map[string]string{
	"fbfc3007-154e-4ecc-8c0b-6e020557d7bd": "iCloud Keychain",
	"dd4ec289-e01d-41c9-bb89-70fa845d4bf2": "iCloud Keychain",
	"ea9b8d66-4d01-1d21-3ce4-b6b48cb575d4": "Google Password Manager",
	"adce0002-35bc-c60a-648b-0b25f1f05503": "Chrome on Mac",
	"08987058-cadc-4b81-b6e1-30de50dcbe96": "Windows Hello",
	"9ddd1817-af5a-4672-a2b9-3e3dd95000a9": "Windows Hello",
	"6028b017-b1d4-4c02-b4b3-afcdafc96bb2": "Windows Hello",
	"bada5566-a7aa-401f-bd96-45619a55120d": "1Password",
	"d548826e-79b4-db40-a3d8-11116f7e8349": "Bitwarden",
	"531126d6-e717-415c-9320-3d9aa6981239": "Dashlane",
	"b84e4048-15dc-4dd0-8640-f4f60813c8af": "NordPass",
	"0ea242b4-43c4-4a1b-8b17-dd6d0b6baec6": "Keeper",
	"891494da-2c90-4d31-a9cd-4eab0aed1309": "Sésame",
	"b5397666-4885-aa6b-cebf-e52262a439a2": "Chromium Browser",
}

const defaultName = "Passkey"

// DisplayName returns "Passkey · <Provider>" for a known AAGUID and "Passkey"
// otherwise (including the all-zero AAGUID that privacy-preserving
// authenticators report).
func DisplayName(aaguid []byte) string {
	id, err := uuid.FromBytes(aaguid)
	if err != nil {
		return defaultName
	}
	if provider, ok := providerByAAGUID[id.String()]; ok {
		return defaultName + " · " + provider
	}
	return defaultName
}

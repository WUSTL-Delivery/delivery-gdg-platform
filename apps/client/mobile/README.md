# Mobile (iOS)

BearCarts for iPhone: a native SwiftUI app, for iOS 26 and later. A student picks where the food comes from and where it should go on a map of campus, enters their order, and follows the cart there live.

- **Apple Maps:** campus pins, walking routes, and a tilted 3D view while a cart is on its way.
- **Native look:** Liquid Glass sheets and buttons, SF Symbols and a layered Liquid Glass app icon.
- **3D cart:** the delivery cart is drawn with RealityKit and drives along the route.
- **Accounts:** a welcome screen, plus an Account page for the name orders are under, phone, usual drop-off and notifications. Sign-in is a placeholder for Google (see below).

**Status:** the app runs end to end against a **mock** cart service and **placeholder** sign-in. It isn't connected to `apps/authoritative`, the fleet platform or the web app's accounts yet. See [Connecting the backend](#connecting-the-backend).

## Build and run

Requires Xcode 26 or later. Nothing else to install.

```sh
cd apps/client/mobile
open BearCarts.xcodeproj
```

Pick an iPhone simulator and press Run.

**Adding files:** add, rename or delete files in `BearCarts/`, `BearCartsTests/` or `BearCartsUITests/` as usual, in Xcode or anywhere else. They're synced folders, so the project picks the changes up by itself.

**Changing project settings** (targets, build settings, Info.plist keys, the scheme): edit `project.yml`, then run [XcodeGen](https://github.com/yonaskolb/XcodeGen) in this folder (`brew install xcodegen`, then `xcodegen`). `BearCarts.xcodeproj` is generated from `project.yml`, so changes made in Xcode's project editor are lost the next time someone runs it. Commit the regenerated project along with `project.yml`.

To run the tests from the command line (Swift Testing unit tests and XCUITest UI tests):

```sh
xcodebuild -scheme BearCarts -destination 'platform=iOS Simulator,name=iPhone 17 Pro' test
```

### Launch arguments

Set these in Product → Scheme → Edit Scheme → Run → Arguments:

- `-sim 10`: simulated delivery speed. 1 = real time, 40 = quick demo.
- `-demo review`: opens signed in, with a trip from the DUC to Olin Library filled in.
- `-demo track`: also requests a cart for that trip.
- `-auth signedIn` / `-auth signedOut`: skips the welcome screen, or forces it.

### On your iPhone

1. Plug the iPhone in and turn on Settings → Privacy & Security → Developer Mode.
2. In Xcode → Settings → Accounts, sign in with your Apple ID.
3. Copy `Config/Local.xcconfig.example` to `Config/Local.xcconfig`. Fill in your Team ID and a bundle ID suffix of your own, such as `.jsmith`. Apple lets only one team sign each bundle ID, so the suffix keeps teammates from clashing. Git ignores this file, so none of it ends up in the repo.
4. Choose the iPhone as the run destination and press Run. The first time, trust the developer in Settings → General → VPN & Device Management.

A free Apple ID's install lasts 7 days. Press Run again to reinstall. If signing says the bundle ID is taken, pick a different `BUNDLE_ID_SUFFIX` in your `Local.xcconfig`.

## Where things live

| Path | What |
| --- | --- |
| `BearCarts/Models/` | Campus places (`Campus.swift`), search ranking, distance and route geometry, ride times, the profile |
| `BearCarts/Services/` | **The seams:** `DeliveryAPI` (the cart service contract), `Router` (routes), `AuthService` (sign-in), and the stand-ins for each |
| `BearCarts/State/` | `TripStore` (pickup, drop-off, order, live delivery) and `AccountStore` (who's signed in, their profile) |
| `BearCarts/Map/` | The campus map, pins, routes, and the 3D cart (`RobotView`, `RobotMotion`) |
| `BearCarts/Views/` | The bottom sheet (search, review and order form, live tracking), the place card, and `Account/` (welcome, account page) |
| `BearCarts/Resources/` | Colours (`Assets.xcassets`), the app icon (`AppIcon.icon`), and the cart model (`robot.usdz`) |
| `BearCartsTests/`, `BearCartsUITests/` | Unit tests and UI tests |
| `Config/` | Shared build settings (`Base.xcconfig`). Your `Local.xcconfig` (signing team, bundle ID suffix) isn't committed |
| `project.yml` | The project's targets and settings. `BearCarts.xcodeproj` is generated from it |

## Connecting the backend

Each stand-in sits behind one protocol, so connecting the real service means writing one type and passing it in. Nothing else changes.

- **Cart service:** implement `DeliveryAPI` (`Services/DeliveryAPI.swift`) and pass it to `TripStore(api:)`. It requests a delivery, streams `DeliveryUpdate`s (status, robot, GPS fix, both legs' paths, ETAs, handoff QR text), and cancels. Today `MockDeliveryService` simulates a small fleet.
- **Routes:** implement `Router` (`Services/Routing.swift`) and pass it to `TripStore(router:)`. Today Apple Maps walking directions stand in for the robot's own routing.
- **Places:** `getKeyNodes()` in `Models/Campus.swift` returns the pickable places. It's async so a backend lookup can replace the built-in list.
- **Profiles:** saved on the device for each account. `save`, `signedIn` and `deleteAccount` in `State/AccountStore.swift` are where a profile endpoint plugs in.

## Sign-in

The welcome screen says **Continue with Google**, but `PlaceholderAuthService` (`Services/AuthService.swift`) stands in for now. It signs in as a sample student (Alex Bear, alex.bear@wustl.edu) and remembers it between launches.

The web app (`apps/client/web`) currently uses its own email and password login. Decide with the web team whether both move to Google, so a student has one account across web and phone.

To connect Google Sign-In:

1. Add the [GoogleSignIn](https://github.com/google/GoogleSignIn-iOS) package in `project.yml`, and create an iOS OAuth client ID in Google Cloud. The client ID goes in Info.plist as `GIDClientID`, with its reversed form as a URL scheme.
2. Write a `GoogleAuthService` that implements `AuthService`. The protocol's doc comment lists which `GIDSignIn` call each method maps to. Check the ID token's `hd` claim is `wustl.edu`, and send the token to the backend.
3. Pass it to `AccountStore(auth:)` in `BearCarts/App/BearCartsApp.swift`.

## The 3D cart

`BearCarts/Resources/robot.usdz` is the v1 cart model, exported from the BearCarts web prototype's three.js model. That prototype isn't in this repo. The lid is the node named `lid`, which the app swings open while the cart is loaded. To change the model, edit it in the prototype, export it from its dev-only `/?export=robot` page, and replace the file here.

## App icon

`BearCarts/Resources/AppIcon.icon` is a layered Liquid Glass icon: a pickup circle, a dotted rail and a drop-off square on WashU red. Open it in Icon Composer (Xcode → Open Developer Tool) to edit.

//go:build !race

package logs

// raceOn says whether the tests run in a race build (several times slower), where absolute time limits are off.
const raceOn = false

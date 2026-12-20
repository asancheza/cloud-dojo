package lab

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

type plannedOperation struct {
	Step   Step
	Result any
}
type stateCheck struct {
	Path   []string
	Value  any
	Exists bool
	Subset bool
}
type guidedObservation struct {
	Result   any
	Changes  []stateCheck
	Bindings map[string]string
}
type GuidedLab struct {
	Base        string
	Plan        []plannedOperation
	SetupCount  int
	References  map[string]any
	Bindings    map[string]string
	Current     int
	Observation *guidedObservation `json:",omitempty"`
}

func jsonValue(value any) (any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var result any
	err = json.Unmarshal(raw, &result)
	return result, err
}

func startGuidedLab(st *State, id, base string) (any, error) {
	if labDefinition(id) == nil {
		return nil, missing("Lab", id)
	}
	if existing := st.GuidedLabs[id]; existing != nil {
		if existing.Current == len(existing.Plan) {
			return verifyGuidedLab(st, id, base)
		}
		return guidedResult(id, existing, base)
	}
	// Plan against a disposable state; none of these resources enter the learner's state.
	draft := emptyState()
	plan := []plannedOperation{}
	draft.trace = &plan
	deployed, err := deployLab(&draft, id, base)
	if err != nil {
		return nil, err
	}
	draft.trace = nil
	result := deployed.(map[string]any)
	setupCount := len(plan)
	for _, step := range result["steps"].([]Step) {
		step.Examples = nil
		plan = append(plan, plannedOperation{Step: step})
	}
	session := &GuidedLab{Base: base, Plan: plan, SetupCount: setupCount, References: result["resources"].(map[string]any), Bindings: map[string]string{}}
	if st.GuidedLabs == nil {
		st.GuidedLabs = map[string]*GuidedLab{}
	}
	st.GuidedLabs[id] = session
	return guidedResult(id, session, base)
}

func resolveValue(value any, session *GuidedLab, base string) (any, error) {
	value, err := jsonValue(value)
	if err != nil {
		return nil, err
	}
	keys := sortedKeys(session.Bindings)
	sort.SliceStable(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	var replace func(any) any
	replace = func(v any) any {
		switch v := v.(type) {
		case string:
			if session.Base != base {
				v = strings.ReplaceAll(v, session.Base, base)
			}
			for _, key := range keys {
				v = strings.ReplaceAll(v, key, session.Bindings[key])
			}
			return v
		case map[string]any:
			for key, item := range v {
				v[key] = replace(item)
			}
			return v
		case []any:
			for i, item := range v {
				v[i] = replace(item)
			}
			return v
		default:
			return v
		}
	}
	return replace(value), nil
}

func guidedStep(session *GuidedLab, base string) (Step, error) {
	step := session.Plan[session.Current].Step
	params, err := resolveValue(step.Params, session, base)
	if err != nil {
		return Step{}, err
	}
	step.Params = Params(params.(map[string]any))
	step.Examples, err = stepExamples(step, base)
	return step, err
}

func guidedResult(id string, session *GuidedLab, base string) (map[string]any, error) {
	catalog, err := labResult(id, session.References, base)
	if err != nil {
		return nil, err
	}
	scenario := catalog.(map[string]any)["steps"].([]Step)
	titleAt := func(index int) string {
		operation := session.Plan[index].Step
		i := index - session.SetupCount
		if i >= 0 && i < len(scenario) && scenario[i].Service == operation.Service && scenario[i].Action == operation.Action {
			return scenario[i].Title
		}
		return operation.Title
	}
	out := map[string]any{"id": id, "completed": session.Current, "total": len(session.Plan), "finished": session.Current == len(session.Plan), "observed": session.Observation != nil}
	titles := []string{}
	for i := range session.Plan[:session.Current] {
		titles = append(titles, titleAt(i))
	}
	out["completed_titles"] = titles
	if session.Current < len(session.Plan) {
		step, err := guidedStep(session, base)
		if err != nil {
			return nil, err
		}
		step.Title = titleAt(session.Current)
		out["step"] = step
		out["phase"] = map[bool]string{true: "Create and configure resources", false: "Practice the scenario"}[session.Current < session.SetupCount]
	}
	if session.Observation != nil {
		out["last_result"] = session.Observation.Result
	}
	return out, nil
}

func isSubset(want, got any) bool {
	if object, ok := want.(map[string]any); ok {
		actual, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for key, value := range object {
			candidate, exists := actual[key]
			if !exists || !isSubset(value, candidate) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(want, got)
}

func trackedState(st *State) (map[string]any, error) {
	value, err := jsonValue(st)
	if err != nil {
		return nil, err
	}
	state := value.(map[string]any)
	delete(state, "Events")
	delete(state, "GuidedLabs")
	return state, nil
}

func stateChanges(before, after map[string]any) []stateCheck {
	checks := []stateCheck{}
	var diff func(map[string]any, map[string]any, []string)
	diff = func(before, after map[string]any, path []string) {
		keys := map[string]bool{}
		for key := range before {
			keys[key] = true
		}
		for key := range after {
			keys[key] = true
		}
		for _, key := range sortedKeys(keys) {
			a, had := before[key]
			b, has := after[key]
			next := append(append([]string{}, path...), key)
			if had == has && reflect.DeepEqual(a, b) {
				continue
			}
			am, aok := a.(map[string]any)
			bm, bok := b.(map[string]any)
			if had && has && aok && bok {
				diff(am, bm, next)
			} else {
				checks = append(checks, stateCheck{Path: next, Value: b, Exists: has, Subset: !had && bok})
			}
		}
	}
	diff(before, after, nil)
	return checks
}

func valueAt(value any, path []string) (any, bool) {
	for _, key := range path {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = object[key]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

func collectBindings(prototype, actual any, bindings map[string]string) {
	expected, ok := prototype.(map[string]any)
	if !ok {
		return
	}
	got, ok := actual.(map[string]any)
	if !ok {
		return
	}
	for key, value := range expected {
		if text, ok := value.(string); ok && (key == "Id" || key == "ID" || strings.HasSuffix(key, "Arn")) {
			if real, ok := got[key].(string); ok && real != text {
				bindings[text] = real
			}
		}
		collectBindings(value, got[key], bindings)
	}
}

func executeObserved(st *State, service, action string, p Params, base string) (any, error) {
	matches := []string{}
	observedParams := p
	if service == "s3" {
		if data, ok := p["Data"].([]byte); ok {
			observedParams = Params{}
			for key, value := range p {
				if key != "Data" {
					observedParams[key] = value
				}
			}
			observedParams["Body"] = string(data)
		}
	}
	input, err := jsonValue(observedParams)
	if err != nil {
		return nil, err
	}
	for _, id := range sortedKeys(st.GuidedLabs) {
		session := st.GuidedLabs[id]
		if session.Current == len(session.Plan) {
			continue
		}
		step := session.Plan[session.Current].Step
		if step.Service != service || step.Action != action {
			continue
		}
		expected, err := resolveValue(step.Params, session, base)
		if err != nil {
			return nil, err
		}
		if isSubset(expected, input) {
			matches = append(matches, id)
		}
	}
	var before map[string]any
	if len(matches) > 0 {
		before, err = trackedState(st)
		if err != nil {
			return nil, err
		}
	}
	out, err := execute(st, service, action, p, base)
	if err != nil || len(matches) == 0 {
		return out, err
	}
	after, err := trackedState(st)
	if err != nil {
		return nil, err
	}
	result := out
	if object, ok := out.(Object); ok {
		result = map[string]any{"Body": string(object.Data), "ETag": object.ETag, "ContentType": object.ContentType, "Size": len(object.Data)}
	}
	result, err = jsonValue(result)
	if err != nil {
		return nil, err
	}
	for _, id := range matches {
		session := st.GuidedLabs[id]
		bindings := map[string]string{}
		collectBindings(session.Plan[session.Current].Result, result, bindings)
		session.Observation = &guidedObservation{Result: result, Changes: stateChanges(before, after), Bindings: bindings}
	}
	return out, nil
}

func verifyGuidedLab(st *State, id, base string) (any, error) {
	session := st.GuidedLabs[id]
	if session == nil {
		return nil, missing("Started lab", id)
	}
	lastObservation := session.Observation
	message := ""
	if session.Current < len(session.Plan) {
		if session.Observation == nil {
			message = "No successful execution of this step's command has been observed. Run it with the displayed parameters and check again."
		} else {
			expected, err := jsonValue(session.Plan[session.Current].Step.Expected)
			if err != nil {
				return nil, err
			}
			if expected != nil {
				for path, want := range expected.(map[string]any) {
					got, exists := valueAt(session.Observation.Result, strings.Split(path, "."))
					if !exists || !reflect.DeepEqual(got, want) {
						message = "The result does not match the expected value at " + path
						break
					}
				}
			}
			state, err := trackedState(st)
			if err != nil {
				return nil, err
			}
			for _, check := range session.Observation.Changes {
				got, exists := valueAt(state, check.Path)
				equal := reflect.DeepEqual(got, check.Value)
				if check.Subset {
					equal = isSubset(check.Value, got)
				}
				if exists != check.Exists || !equal {
					message = "The state has changed since running the step: " + strings.Join(check.Path, ".")
					break
				}
			}
			if message == "" {
				for key, value := range session.Observation.Bindings {
					session.Bindings[key] = value
				}
				session.Current++
				session.Observation = nil
				if session.Current == session.SetupCount {
					refs, err := resolveValue(session.References, session, base)
					if err != nil {
						return nil, err
					}
					resources(st, "labs")[id] = refs.(map[string]any)
				}
			}
		}
	}
	out, err := guidedResult(id, session, base)
	if err != nil {
		return nil, err
	}
	out["verification"] = map[string]any{"passed": message == "", "message": message}
	if lastObservation != nil {
		out["last_result"] = lastObservation.Result
	}
	if session.Current == len(session.Plan) {
		checked, err := checkLab(st, id)
		if err != nil {
			return nil, err
		}
		out["checks"] = checked.(map[string]any)["checks"]
		passed := true
		for _, check := range checked.(map[string]any)["checks"].([]map[string]any) {
			passed = passed && check["passed"] == true
		}
		out["passed"] = passed
	}
	return out, nil
}

func traceOperation(st *State, service, action string, p Params, base string) (any, error) {
	st.traceDepth++
	defer func() { st.traceDepth-- }()
	out, err := executeAction(st, service, action, p, base)
	if err != nil || st.traceDepth != 1 {
		return out, err
	}
	params, err := jsonValue(p)
	if err != nil {
		return nil, err
	}
	result, err := jsonValue(out)
	if err != nil {
		return nil, err
	}
	name := text(p, "Name")
	if name == "" {
		name = text(p, "Bucket")
	}
	if name == "" {
		name = text(p, "Container")
	}
	title := fmt.Sprintf("%s / %s", service, action)
	if name != "" {
		title += ": " + name
	}
	*st.trace = append(*st.trace, plannedOperation{Step: Step{Title: title, Service: service, Action: action, Params: Params(params.(map[string]any))}, Result: result})
	return out, nil
}

package bootstrap

import "fmt"

func ordered(items []Provider) ([]Provider, error) {
	index := map[string]Provider{}
	for _, p := range items {
		if p.Name == "" || p.Factory == nil || index[p.Name].Factory != nil {
			return nil, fmt.Errorf("invalid or duplicate provider %q", p.Name)
		}
		index[p.Name] = p
	}
	var result []Provider
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(name string) error {
		if done[name] {
			return nil
		}
		if visiting[name] {
			return fmt.Errorf("component dependency cycle at %q", name)
		}
		p, ok := index[name]
		if !ok {
			return fmt.Errorf("missing component %q", name)
		}
		visiting[name] = true
		for _, dep := range p.DependsOn {
			if err := visit(dep); err != nil {
				return err
			}
		}
		done[name] = true
		result = append(result, p)
		return nil
	}
	for _, p := range items {
		if err := visit(p.Name); err != nil {
			return nil, err
		}
	}
	return result, nil
}

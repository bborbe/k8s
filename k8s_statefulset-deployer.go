// Copyright (c) 2024 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package k8s

import (
	"context"

	"github.com/bborbe/errors"
	"github.com/golang/glog"
	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	k8s_kubernetes "k8s.io/client-go/kubernetes"
)

//counterfeiter:generate -o mocks/k8s-statefulset-deployer.go --fake-name K8sStatefulSetDeployer . StatefulSetDeployer
type StatefulSetDeployer interface {
	Deploy(ctx context.Context, statefulSet appsv1.StatefulSet) error
	Undeploy(ctx context.Context, namespace Namespace, name Name) error
}

func NewStatefulSetDeployer(
	clientset k8s_kubernetes.Interface,
) StatefulSetDeployer {
	return &statefulSetDeployer{
		clientset: clientset,
	}
}

type statefulSetDeployer struct {
	clientset k8s_kubernetes.Interface
}

func (s *statefulSetDeployer) Deploy(ctx context.Context, statefulSet appsv1.StatefulSet) error {
	existing, err := s.clientset.AppsV1().
		StatefulSets(statefulSet.Namespace).
		Get(ctx, statefulSet.Name, metav1.GetOptions{})
	if err != nil {
		_, err = s.clientset.AppsV1().
			StatefulSets(statefulSet.Namespace).
			Create(ctx, &statefulSet, metav1.CreateOptions{})
		if err != nil {
			return errors.Wrap(ctx, err, "create statefulSet failed")
		}
		glog.V(3).Infof("statefulSet %s created successful", statefulSet.Name)
		return nil
	}
	// Update path: merge only the mutable spec fields into the live object.
	// Immutable fields (selector, serviceName, volumeClaimTemplates) must not be
	// sent on update — the API server rejects any change to them.
	// The pod template is taken from the desired object except for its
	// annotations, which are merged so keys written by other tools survive.
	// Consequence: dropping an annotation from the desired template no longer
	// removes it from the live object.
	livePodTemplateAnnotations := existing.Spec.Template.Annotations
	existing.Spec.Template = statefulSet.Spec.Template
	existing.Spec.Template.Annotations = mergePodTemplateAnnotations(
		livePodTemplateAnnotations,
		statefulSet.Spec.Template.Annotations,
	)
	// Preserve an operator's scale-to-zero: keep the live replicas when the live
	// count is a non-nil 0 and the desired count is non-nil and greater than 0.
	// In every other case the desired count wins.
	if existing.Spec.Replicas == nil || *existing.Spec.Replicas != 0 ||
		statefulSet.Spec.Replicas == nil || *statefulSet.Spec.Replicas == 0 {
		existing.Spec.Replicas = statefulSet.Spec.Replicas
	}
	existing.Spec.UpdateStrategy = statefulSet.Spec.UpdateStrategy
	existing.Spec.RevisionHistoryLimit = statefulSet.Spec.RevisionHistoryLimit
	existing.Spec.MinReadySeconds = statefulSet.Spec.MinReadySeconds
	if statefulSet.Spec.PersistentVolumeClaimRetentionPolicy != nil {
		existing.Spec.PersistentVolumeClaimRetentionPolicy = statefulSet.Spec.PersistentVolumeClaimRetentionPolicy
	}
	if statefulSet.Spec.Ordinals != nil {
		existing.Spec.Ordinals = statefulSet.Spec.Ordinals
	}
	_, err = s.clientset.AppsV1().
		StatefulSets(statefulSet.Namespace).
		Update(ctx, existing, metav1.UpdateOptions{})
	if err != nil {
		return errors.Wrap(ctx, err, "update statefulSet failed")
	}
	glog.V(3).Infof("statefulSet %s updated successful", statefulSet.Name)
	return nil

}

func (s *statefulSetDeployer) Undeploy(ctx context.Context, namespace Namespace, name Name) error {
	_, err := s.clientset.AppsV1().
		StatefulSets(namespace.String()).
		Get(ctx, name.String(), metav1.GetOptions{})
	if err != nil {
		glog.V(4).Infof("statefulSet '%s' not found => skip", name)
		return nil
	}
	if err := s.clientset.AppsV1().StatefulSets(namespace.String()).Delete(ctx, name.String(), metav1.DeleteOptions{}); err != nil {
		return err
	}
	glog.V(3).Infof("delete %s completed", name)
	return nil
}

// mergePodTemplateAnnotations returns the union of the live pod template's
// annotations and the desired ones. Keys present in desired win. A nil map on
// either side is treated as empty. When either side is non-empty the result is
// a newly allocated map; when both are empty the desired map is returned
// unchanged (nil stays nil). Neither input map is ever mutated.
func mergePodTemplateAnnotations(
	live map[string]string,
	desired map[string]string,
) map[string]string {
	if len(live) == 0 && len(desired) == 0 {
		return desired
	}
	result := make(map[string]string, len(live)+len(desired))
	for key, value := range live {
		result[key] = value
	}
	for key, value := range desired {
		result[key] = value
	}
	return result
}
